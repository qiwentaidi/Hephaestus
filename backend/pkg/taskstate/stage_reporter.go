package taskstate

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hephaestus-backend/pkg/database"
)

type stageReporterKey struct{}

// WithStageReporter installs a module-agnostic stage reporter on the context.
// The scan agent uses it to persist stages from worker-side scanners that do
// not own the task checkpoint (agent item execution).
func WithStageReporter(ctx context.Context, report func(context.Context, string, string) error) context.Context {
	if report == nil {
		return ctx
	}
	return context.WithValue(ctx, stageReporterKey{}, report)
}

func ReportStage(ctx context.Context, stage, label string) error {
	if ctx == nil {
		return nil
	}
	report, ok := ctx.Value(stageReporterKey{}).(func(context.Context, string, string) error)
	if !ok || report == nil {
		return nil
	}
	return report(ctx, stage, label)
}

// AppendStageEvents merges timeline entries into the module checkpoint without
// touching scan progress or status. Combination modules store events under
// moduleCheckpoints so the parent summary still aggregates a single timeline.
func AppendStageEvents(db *gorm.DB, taskID string, version int, module string, combination bool, events []StageEvent) error {
	if db == nil || len(events) == 0 {
		return nil
	}
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		var task database.VulnScanTask
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND version = ?", taskID, version).First(&task).Error; err != nil {
			return err
		}
		if task.Status == StatusCancelled || task.Status == StatusDeleting {
			return nil
		}
		if combination {
			modules := moduleCheckpoints(ParseCheckpoint(task.CheckpointJSON))
			previous := modules[module]
			meta := make(map[string]interface{}, len(previous.Meta)+1)
			for key, value := range previous.Meta {
				meta[key] = value
			}
			if merged := mergeCheckpointEvents(previous.Meta["stageEvents"], events); len(merged) > 0 {
				meta["stageEvents"] = merged
			}
			modules[module] = Checkpoint{Stage: previous.Stage, Progress: previous.Progress, Meta: meta, UpdatedAt: now}
			raw := MarshalCheckpoint("combination", task.Progress, map[string]interface{}{moduleCheckpointsKey: modules})
			return tx.Model(&database.VulnScanTask{}).
				Where("id = ? AND version = ?", taskID, version).
				Updates(map[string]interface{}{
					"checkpoint_json": CombinationSummaryCheckpoint(raw, task.Progress),
					"updated_at":      now,
				}).Error
		}
		checkpoint := ParseCheckpoint(task.CheckpointJSON)
		meta := make(map[string]interface{}, len(checkpoint.Meta)+1)
		for key, value := range checkpoint.Meta {
			meta[key] = value
		}
		if merged := mergeCheckpointEvents(checkpoint.Meta["stageEvents"], events); len(merged) > 0 {
			meta["stageEvents"] = merged
		}
		return tx.Model(&database.VulnScanTask{}).
			Where("id = ? AND version = ?", taskID, version).
			Updates(map[string]interface{}{
				"checkpoint_json": MarshalCheckpoint(checkpoint.Stage, checkpoint.Progress, meta),
				"updated_at":      now,
			}).Error
	})
}
