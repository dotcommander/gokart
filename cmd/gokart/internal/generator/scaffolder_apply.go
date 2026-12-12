package generator

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Apply walks the template filesystem and renders templates to targetDir.
// Files that render to empty content (whitespace only) are skipped.
//
//nolint:gocognit // orchestration function, complexity is inherent
func Apply(fsys fs.FS, root string, targetDir string, data TemplateData, opts ApplyOptions) (result *ApplyResult, err error) {
	normalizedOpts, err := normalizeApplyOptions(opts)
	if err != nil {
		return nil, err
	}

	targetRoot, err := filepath.Abs(targetDir)
	if err != nil {
		return nil, fmt.Errorf("resolve target directory %q: %w", targetDir, err)
	}

	apply := func() error {
		plan, planErr := buildPlan(fsys, root, targetDir, data, normalizedOpts.ExistingFilePolicy)
		if planErr != nil {
			return planErr
		}

		result = collectResult(plan, normalizedOpts.DryRun)
		if normalizedOpts.DryRun {
			return nil
		}

		journal, journalErr := beginApplyJournal(targetRoot)
		if journalErr != nil {
			return journalErr
		}
		if writeErr := applyPlanWrites(plan, result, journal, root, normalizedOpts); writeErr != nil {
			return journal.rollbackWithError(writeErr)
		}
		if completeErr := journal.markCompleted(); completeErr != nil {
			return completeErr
		}
		if err := journal.cleanup(); err != nil {
			return err
		}
		if normalizedOpts.afterPublish != nil {
			return normalizedOpts.afterPublish(result)
		}
		return nil
	}

	if normalizedOpts.DryRun {
		err = apply()
		return result, err
	}
	err = withTargetMutationLock(targetRoot, apply)
	return result, err
}

func applyPlanWrites(plan []plannedFile, result *ApplyResult, journal *applyJournal, templateRoot string, opts ApplyOptions) error {
	for _, file := range plan {
		action := rollbackAction{Root: file.TargetRoot, Path: file.DestPath}
		perm := fs.FileMode(0644)
		switch file.Action {
		case planActionCreate:
			action.Kind = rollbackRemove
			if err := ensureCreateStateUnchanged(file); err != nil {
				return err
			}
		case planActionOverwrite:
			if err := ensureOverwriteStateUnchanged(file); err != nil {
				return err
			}
			action.Kind, action.Content, action.Mode = rollbackRestore, file.Existing, file.ExistingMode
			if file.ExistingMode != 0 {
				perm = file.ExistingMode
			}
		case planActionSkip, planActionUnchanged:
			continue
		}
		if err := journal.write(action, file.Rendered, perm); err != nil {
			return err
		}
		if file.Action == planActionCreate {
			result.Created = append(result.Created, file.RelPath)
		} else {
			result.Overwritten = append(result.Overwritten, file.RelPath)
		}
	}
	if opts.SkipManifest {
		return nil
	}
	data, err := renderScaffoldManifest(templateRoot, plan, opts)
	if err != nil {
		return fmt.Errorf("render scaffold manifest: %w", err)
	}
	return journal.writePath(filepath.Join(journal.State.TargetRoot, scaffoldManifestPath), data)
}

func (j *applyJournal) writePath(path string, data []byte) error {
	action, err := rollbackActionForPath(j.State.TargetRoot, path)
	if err != nil {
		return err
	}
	return j.write(action, data, 0644)
}

func (j *applyJournal) write(action rollbackAction, data []byte, perm fs.FileMode) error {
	action.ExpectedExists = true
	action.ExpectedHash = sha256Hex(data)
	action.ExpectedSize = int64(len(data))
	action.ExpectedMode = perm
	if err := ensureNoSymlinkFromRoot(action.Root, action.Path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(action.Path), 0755); err != nil {
		return fmt.Errorf("create directory for %s: %w", action.Path, err)
	}
	index, err := j.appendAction(action)
	if err != nil {
		return err
	}
	if err := j.ensureOriginal(index); err != nil {
		return err
	}
	if err := writeFileAtomic(action.Path, data, perm); err != nil {
		return err
	}
	return j.markActionApplied(index)
}

func (j *applyJournal) removePath(path string) error {
	action, err := rollbackActionForPath(j.State.TargetRoot, path)
	if err != nil {
		return err
	}
	action.ExpectedAbsent = true
	index, err := j.appendAction(action)
	if err != nil {
		return err
	}
	if err := j.ensureOriginal(index); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	if err := syncDirBestEffort(filepath.Dir(path)); err != nil {
		return err
	}
	return j.markActionApplied(index)
}

// Recheck after persisting intent, immediately before publishing the change.
func (j *applyJournal) ensureOriginal(index int) error {
	entry := j.State.Actions[index]
	path, err := safeDestinationPath(j.State.TargetRoot, filepath.FromSlash(entry.RelPath))
	if err != nil {
		return err
	}
	ok, err := journalEntryMatchesOriginalState(path, entry)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("destination %s changed before publication", path)
	}
	return nil
}

func (j *applyJournal) rollbackWithError(cause error) error {
	if err := j.rollback(); err != nil {
		return fmt.Errorf("%w; rollback failed: %w", cause, err)
	}
	return cause
}

func rollbackActionForPath(targetRoot, path string) (rollbackAction, error) {
	if err := ensureNoSymlinkFromRoot(targetRoot, path); err != nil {
		return rollbackAction{}, fmt.Errorf("destination path is unsafe: %w", err)
	}

	info, err := assertRegularFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return rollbackAction{Kind: rollbackRemove, Root: targetRoot, Path: path}, nil
		}
		var nrf *notRegularFileError
		if errors.As(err, &nrf) {
			return rollbackAction{}, fmt.Errorf("destination path %s %s", filepath.ToSlash(path), nrf.Reason)
		}
		return rollbackAction{}, fmt.Errorf("inspect destination path: %w", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return rollbackAction{}, fmt.Errorf("read destination path: %w", err)
	}

	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0644
	}

	return rollbackAction{
		Kind:    rollbackRestore,
		Root:    targetRoot,
		Path:    path,
		Content: content,
		Mode:    mode,
	}, nil
}
