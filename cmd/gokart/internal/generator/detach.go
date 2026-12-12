package generator

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

const (
	gokartImportPrefix = "github.com/dotcommander/gokart"
	appConfigPath      = "internal/app/config.go"
)

type detachPlan struct {
	Writes       []plannedFile
	GoModCoupled bool
}

// Detach rewrites generated GoKart wiring files to import upstream packages
// directly, tidies the module, and removes the manifest.
func (s *Service) Detach(ctx context.Context, request DetachRequest, runtime Runtime) (DetachResult, error) {
	result := DetachResult{DryRun: request.DryRun, VerifyRequested: request.Verify}
	var err error
	mutate := func() error {
		plan, err := planDetach(request, &result)
		if err != nil {
			return err
		}
		if plan == nil || request.DryRun {
			return nil
		}
		return s.applyDetach(ctx, request, plan, &result, runtime)
	}
	if request.DryRun {
		err = mutate()
	} else {
		err = withTargetMutationLock(request.Dir, mutate)
	}
	return result, err
}

func planDetach(req DetachRequest, result *DetachResult) (*detachPlan, error) {
	manifest, done, err := detachManifest(req, result)
	if err != nil || done {
		return nil, err
	}
	goMod, err := os.ReadFile(filepath.Join(req.Dir, "go.mod"))
	if err != nil {
		return nil, wrapAddFlowError(fmt.Errorf("read go.mod: %w", err), ErrorScaffoldFailed)
	}
	plan := &detachPlan{GoModCoupled: bytes.Contains(goMod, []byte(gokartImportPrefix))}
	rendered, err := renderDetachData(manifest, req.Dir)
	if err != nil {
		return nil, err
	}
	if err := collectDetachFiles(req, manifest, rendered, plan, result); err != nil {
		return nil, err
	}
	sort.Slice(plan.Writes, func(i, j int) bool { return plan.Writes[i].RelPath < plan.Writes[j].RelPath })
	for _, file := range plan.Writes {
		result.FilesOverwritten = append(result.FilesOverwritten, file.RelPath)
	}
	return plan, nil
}

// detachManifest returns the manifest, or done=true when the request needs
// no further planning (already-detached marker is set on result).
func detachManifest(req DetachRequest, result *DetachResult) (*scaffoldManifest, bool, error) {
	if _, err := os.Stat(filepath.Join(req.Dir, scaffoldManifestPath)); os.IsNotExist(err) && looksLikeFlatProject(req.Dir) {
		return nil, false, wrapAddFlowError(errors.New("gokart detach: flat projects have no GoKart runtime import; nothing to detach"), ErrorFlatModeUnsupported)
	}
	if _, statErr := os.Stat(filepath.Join(req.Dir, scaffoldManifestPath)); os.IsNotExist(statErr) && projectFreeOfGokart(req.Dir) {
		result.AlreadyDetached = true
		return nil, true, nil
	}
	manifest, err := readAddManifest(req.Dir)
	if err != nil {
		return nil, false, wrapAddFlowError(err, ErrorManifestNotFound)
	}
	if isFlatProject(manifest) {
		return nil, false, wrapAddFlowError(errors.New("gokart detach: flat projects have no GoKart runtime import; nothing to detach"), ErrorFlatModeUnsupported)
	}
	return manifest, false, nil
}

func renderDetachData(manifest *scaffoldManifest, dir string) (map[string][]byte, error) {
	module, current := detectCurrentIntegrations(manifest, dir)
	data, err := inferTemplateData(manifest, dir, current, nil, module)
	if err != nil {
		return nil, wrapAddFlowError(fmt.Errorf("infer project state: %w", err), ErrorScaffoldFailed)
	}
	rendered, err := renderDetachFiles(data)
	if err != nil {
		return nil, wrapAddFlowError(fmt.Errorf("render templates: %w", err), ErrorScaffoldFailed)
	}
	return rendered, nil
}

func collectDetachFiles(req DetachRequest, manifest *scaffoldManifest, rendered map[string][]byte, plan *detachPlan, result *DetachResult) error {
	for relPath, content := range rendered {
		file, err := planRewrite(req.Dir, relPath, content)
		if err != nil {
			return wrapAddFlowError(err, ErrorScaffoldFailed)
		}
		if !bytes.Contains(file.Existing, []byte(gokartImportPrefix)) {
			continue
		}
		if err := approveRewrite(file, manifest, req.Force, &result.Warnings); err != nil {
			return err
		}
		plan.Writes = append(plan.Writes, file)
	}
	return nil
}

// projectFreeOfGokart reports whether go.mod and the generated wiring files
// contain no GoKart references. A missing go.mod means it is not a project.
func projectFreeOfGokart(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return false
	}
	for _, rel := range []string{goModName, appContextPath, appConfigPath, commandsRootPath} {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return false
		}
		if bytes.Contains(data, []byte(gokartImportPrefix)) {
			return false
		}
	}
	return true
}

func renderDetachFiles(data TemplateData) (map[string][]byte, error) {
	files, err := renderIntegrationFiles(data)
	if err != nil {
		return nil, err
	}
	if data.UseGlobal {
		rendered, err := renderTemplate(templates, templateRootStructured+"/internal/app/config.go.tmpl", data)
		if err != nil {
			return nil, fmt.Errorf("render %s: %w", appConfigPath, err)
		}
		if len(bytes.TrimSpace(rendered)) > 0 {
			files[appConfigPath] = rendered
		}
	}
	return files, nil
}

func (s *Service) applyDetach(ctx context.Context, req DetachRequest, plan *detachPlan, result *DetachResult, runtime Runtime) error {
	journal, err := applyAddFileWrites(req.Dir, plan.Writes)
	if err != nil {
		return err
	}
	if len(plan.Writes) > 0 || plan.GoModCoupled {
		err = journal.withDependencyFiles(func() error {
			return s.runCheckedGoCommand(ctx, req.Dir, runtime, &result.Checks, "mod", "tidy")
		})
		if err != nil {
			return wrapAddFlowError(journal.rollbackWithError(fmt.Errorf("go mod tidy: %w", err)), ErrorScaffoldFailed)
		}
	}
	if err := journal.removePath(filepath.Join(req.Dir, scaffoldManifestPath)); err != nil {
		return wrapAddFlowError(journal.rollbackWithError(fmt.Errorf("remove manifest: %w", err)), ErrorScaffoldFailed)
	}
	if err := journal.markCompleted(); err != nil {
		return wrapAddFlowError(fmt.Errorf("finalize detach journal: %w", err), ErrorScaffoldFailed)
	}
	if err := journal.cleanup(); err != nil {
		return wrapAddFlowError(fmt.Errorf("cleanup detach journal: %w", err), ErrorScaffoldFailed)
	}
	result.ManifestRemoved = true
	if !req.Verify {
		return nil
	}
	if err := s.verify(ctx, req.Dir, runtime, verificationPlan{Timeout: req.VerifyTimeout}, &result.Checks); err != nil {
		return &OperationError{Kind: ErrorVerifyFailed, Partial: true, Err: fmt.Errorf("verification failed: %w", err)}
	}
	result.VerifyPassed = true
	return nil
}
