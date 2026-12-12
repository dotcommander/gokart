package generator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type addRequest struct {
	Dir           string
	Integrations  []string
	DryRun        bool
	Force         bool
	Verify        bool
	VerifyTimeout time.Duration
}

type addPlan struct {
	Manifest      *scaffoldManifest
	ToAdd         []string
	Data          TemplateData
	RenderedFiles map[string][]byte
	Writes        []plannedFile
}

func (s *Service) Add(ctx context.Context, request AddRequest, runtime Runtime) (AddResult, error) {
	integrations, err := collectAddIntegrations(request.Integrations)
	if err != nil || len(integrations) == 0 {
		if err == nil {
			err = errors.New("specify at least one integration: sqlite, postgres, ai, redis")
		}
		return AddResult{}, &OperationError{Kind: ErrorInvalidArguments, Err: err}
	}
	req := addRequest{
		Dir: request.Dir, Integrations: integrations, DryRun: request.DryRun,
		Force: request.Force, Verify: request.Verify, VerifyTimeout: request.VerifyTimeout,
	}
	result := AddResult{Integrations: append([]string(nil), integrations...), DryRun: req.DryRun, VerifyRequested: req.Verify}
	var plan *addPlan
	mutate := func() error {
		plan, err = planAddChanges(req, &result, s.deps.GeneratorVersion)
		if err != nil || req.DryRun || len(plan.ToAdd) == 0 {
			return err
		}
		return s.applyAddChanges(ctx, req, plan, &result, runtime)
	}
	if req.DryRun {
		err = mutate()
	} else {
		err = withTargetMutationLock(req.Dir, mutate)
	}
	if err != nil {
		return result, err
	}
	return result, nil
}

func wrapAddFlowError(err error, kind ErrorKind) error {
	if err == nil {
		return nil
	}
	return &OperationError{Kind: kind, Err: err}
}

func collectAddIntegrations(args []string) ([]string, error) {
	seen := make(map[string]bool, len(args))
	requested := make([]string, 0, len(args))
	for _, arg := range args {
		name := strings.ToLower(strings.TrimSpace(arg))
		if _, ok := integrationRegistry[name]; !ok {
			return nil, fmt.Errorf("unknown integration: %s (valid: sqlite, postgres, ai, redis)", name)
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		requested = append(requested, name)
	}

	return requested, nil
}

func planAddChanges(req addRequest, output *addCommandOutput, generatorVersion ...string) (*addPlan, error) {
	if _, err := os.Stat(filepath.Join(req.Dir, scaffoldManifestPath)); os.IsNotExist(err) && looksLikeFlatProject(req.Dir) {
		return nil, flatAddUnsupportedError()
	}
	manifest, err := readAddManifest(req.Dir)
	if err != nil {
		return nil, wrapAddFlowError(err, ErrorManifestNotFound)
	}
	if generatorVersionSkewed(manifest, generatorVersion) {
		output.Warnings = append(output.Warnings, fmt.Sprintf("project was scaffolded by gokart %s but you are running %s; templates may not match the original project layout", manifest.GeneratorVersion, generatorVersion[0]))
	}

	// Warn (non-fatal) on template-version skew: a project scaffolded by an
	// older gokart may not match templates rendered by the running version.
	if isFlatProject(manifest) {
		return nil, flatAddUnsupportedError()
	}

	goModModule, current := detectCurrentIntegrations(manifest, req.Dir)

	toAdd := classifyRequestedIntegrations(req.Integrations, current, output)
	output.Added = append(output.Added[:0], toAdd...)

	if len(toAdd) == 0 {
		return &addPlan{Manifest: manifest}, nil
	}

	data, err := inferTemplateData(manifest, req.Dir, current, toAdd, goModModule)
	if err != nil {
		return nil, wrapAddFlowError(fmt.Errorf("infer project state: %w", err), ErrorScaffoldFailed)
	}

	renderedFiles, err := renderIntegrationFiles(data)
	if err != nil {
		return nil, wrapAddFlowError(fmt.Errorf("render templates: %w", err), ErrorScaffoldFailed)
	}

	renderedPaths := make([]string, 0, len(renderedFiles))
	for relPath := range renderedFiles {
		renderedPaths = append(renderedPaths, relPath)
	}
	sort.Strings(renderedPaths)

	writes, err := planRewrites(req, manifest, renderedPaths, renderedFiles, output)
	if err != nil {
		return nil, err
	}

	return &addPlan{
		Manifest:      manifest,
		ToAdd:         toAdd,
		Data:          data,
		RenderedFiles: renderedFiles,
		Writes:        writes,
	}, nil
}

func looksLikeFlatProject(dir string) bool {
	_, mainErr := os.Stat(filepath.Join(dir, "main.go"))
	_, modErr := os.Stat(filepath.Join(dir, "go.mod"))
	_, cmdErr := os.Stat(filepath.Join(dir, "cmd", "main.go"))
	return mainErr == nil && modErr == nil && os.IsNotExist(cmdErr)
}

func flatAddUnsupportedError() error {
	return wrapAddFlowError(errors.New("gokart add requires a managed structured project; add the relevant GoKart package to this flat project manually, or start future growable projects with `gokart new <name> --structured`"), ErrorFlatModeUnsupported)
}

func generatorVersionSkewed(manifest *scaffoldManifest, versions []string) bool {
	return len(versions) > 0 && manifest.GeneratorVersion != "" && manifest.GeneratorVersion != versions[0]
}

func classifyRequestedIntegrations(requested []string, current *manifestIntegrations, output *addCommandOutput) []string {
	toAdd := make([]string, 0, len(requested))
	for _, name := range requested {
		if integrationEnabled(current, name) {
			output.AlreadyPresent = append(output.AlreadyPresent, name)
			continue
		}
		toAdd = append(toAdd, name)
	}
	return toAdd
}

func planRewrites(req addRequest, manifest *scaffoldManifest, paths []string, files map[string][]byte, output *addCommandOutput) ([]plannedFile, error) {
	writes := make([]plannedFile, 0, len(paths))
	for _, path := range paths {
		file, err := planRewrite(req.Dir, path, files[path])
		if err != nil {
			return nil, wrapAddFlowError(err, ErrorScaffoldFailed)
		}
		if file.Action == planActionCreate {
			output.FilesCreated = append(output.FilesCreated, path)
		} else {
			if err := approveRewrite(file, manifest, req.Force, &output.Warnings); err != nil {
				return nil, err
			}
			output.FilesOverwritten = append(output.FilesOverwritten, path)
		}
		writes = append(writes, file)
	}
	return writes, nil
}

func planRewrite(dir, path string, data []byte) (plannedFile, error) {
	file, _, err := planDestination(dir, filepath.FromSlash(path), data, ExistingFilePolicyOverwrite)
	return file, err
}

func approveRewrite(file plannedFile, manifest *scaffoldManifest, force bool, warnings *[]string) error {
	if managedContentMatches(manifest, file) {
		return nil
	}
	if !force {
		return &OperationError{Kind: ErrorExistingFileConflict, Conflicts: []string{file.RelPath}, Err: fmt.Errorf("file %s has been modified (use --force to overwrite)", file.RelPath)}
	}
	*warnings = append(*warnings, "force-overwriting modified file: "+file.RelPath)
	return nil
}

func (s *Service) applyAddChanges(ctx context.Context, req addRequest, plan *addPlan, output *addCommandOutput, runtime Runtime) error {
	journal, err := applyAddFileWrites(req.Dir, plan.Writes)
	if err != nil {
		return err
	}
	err = journal.withDependencyFiles(func() error {
		return s.addGoDependencies(ctx, req.Dir, plan.ToAdd, runtime, &output.Checks)
	})
	if err != nil {
		return wrapAddFlowError(journal.rollbackWithError(fmt.Errorf("add dependencies: %w", err)), ErrorScaffoldFailed)
	}
	manifest, err := renderAddManifest(plan.Manifest, plan.Data, plan.RenderedFiles)
	if err == nil {
		err = journal.writePath(filepath.Join(req.Dir, scaffoldManifestPath), manifest)
	}
	if err != nil {
		return wrapAddFlowError(journal.rollbackWithError(fmt.Errorf("update manifest: %w", err)), ErrorScaffoldFailed)
	}

	if err := journal.markCompleted(); err != nil {
		return wrapAddFlowError(fmt.Errorf("finalize add journal: %w", err), ErrorScaffoldFailed)
	}
	if err := journal.cleanup(); err != nil {
		return wrapAddFlowError(fmt.Errorf("cleanup add journal: %w", err), ErrorScaffoldFailed)
	}

	if !req.Verify {
		return nil
	}

	if err := s.verify(ctx, req.Dir, runtime, verificationPlan{Timeout: req.VerifyTimeout, Tidy: true}, &output.Checks); err != nil {
		output.VerifyPassed = false
		return &OperationError{Kind: ErrorVerifyFailed, Partial: true, Err: fmt.Errorf("verification failed: %w", err)}
	}
	output.VerifyPassed = true

	return nil
}

func applyAddFileWrites(dir string, writes []plannedFile) (*applyJournal, error) {
	journal, err := beginApplyJournal(dir)
	if err != nil {
		return nil, wrapAddFlowError(fmt.Errorf("begin add journal: %w", err), ErrorScaffoldFailed)
	}
	if err := applyPlanWrites(writes, &ApplyResult{}, journal, "", ApplyOptions{SkipManifest: true}); err != nil {
		return nil, wrapAddFlowError(journal.rollbackWithError(err), ErrorScaffoldFailed)
	}
	return journal, nil
}
