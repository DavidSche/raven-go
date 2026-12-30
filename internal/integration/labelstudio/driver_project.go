package labelstudio

import "context"

func (d *LabelStudioDriver) Setup(project, schema string) (string, error) {
	d.mu.Lock()
	d.projects[project] = &ProjectState{
		LabelConfig:  schema,
		ModelVersion: d.modelVersion,
	}
	d.mu.Unlock()
	d.log.Infow("setup completed", "project", project, "totalProjects", len(d.projects))
	return d.modelVersion, nil
}

func (d *LabelStudioDriver) GetProjectState(project string) *ProjectState {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.projects[project]
}

func (d *LabelStudioDriver) HandleWebhook(ctx context.Context, action string, project any) error {
	d.log.Infow("webhook received", "action", action, "project", project)
	switch action {
	case "ANNOTATION_CREATED", "ANNOTATION_UPDATED", "ANNOTATION_DELETED":
		d.log.Infow("annotation event received", "action", action)
	case "START_TRAINING":
		d.log.Infow("training request received (Phase 4)")
	default:
		d.log.Warnw("unknown webhook action", "action", action)
	}
	return nil
}
