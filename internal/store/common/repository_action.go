package common

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
//  Action CRUD
// ============================================================

func (r *Repository) SaveAction(ctx context.Context, a *model.ActionDef) error {
	params := MustMarshal(a.Params)
	now := time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO actions (id, name, type, params, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s)
		ON CONFLICT(id) DO UPDATE SET
			name=EXCLUDED.name, type=EXCLUDED.type, params=EXCLUDED.params, updated_at=EXCLUDED.updated_at`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5)),
		a.ID, a.Name, a.Type, params, now, now,
	)
	if err != nil {
		return fmt.Errorf("save action: %w", err)
	}
	return nil
}

func (r *Repository) GetAction(ctx context.Context, actionID string) (*model.ActionDef, error) {
	var a model.ActionDef
	var params string
	err := r.DB.QueryRowContext(ctx,
		`SELECT id, name, type, params FROM actions WHERE id=`+r.Dialect.Placeholder(0), actionID).Scan(&a.ID, &a.Name, &a.Type, &params)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query action: %w", err)
	}
	if err := MustUnmarshal(params, &a.Params); err != nil {
		return nil, fmt.Errorf("unmarshal params: %w", err)
	}
	return &a, nil
}

func (r *Repository) ListActions(ctx context.Context) ([]*model.ActionDef, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT id, name, type, params FROM actions ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("query actions: %w", err)
	}
	defer rows.Close()

	var result []*model.ActionDef
	for rows.Next() {
		var a model.ActionDef
		var params string
		if err := rows.Scan(&a.ID, &a.Name, &a.Type, &params); err != nil {
			return nil, fmt.Errorf("scan action: %w", err)
		}
		if err := MustUnmarshal(params, &a.Params); err != nil {
			return nil, fmt.Errorf("unmarshal params: %w", err)
		}
		result = append(result, &a)
	}
	return result, nil
}

// ListActionsByScenario 查询场景关联的所有动作
func (r *Repository) ListActionsByScenario(ctx context.Context, scenarioID string) ([]*model.ActionDef, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT a.id, a.name, a.type, a.params FROM actions a JOIN action_scenarios acs ON a.id = acs.action_id WHERE acs.scenario_id=`+r.Dialect.Placeholder(0)+` ORDER BY a.created_at`, scenarioID)
	if err != nil {
		return nil, fmt.Errorf("query actions by scenario: %w", err)
	}
	defer rows.Close()

	var result []*model.ActionDef
	for rows.Next() {
		var a model.ActionDef
		var params string
		if err := rows.Scan(&a.ID, &a.Name, &a.Type, &params); err != nil {
			return nil, fmt.Errorf("scan action: %w", err)
		}
		if err := MustUnmarshal(params, &a.Params); err != nil {
			return nil, fmt.Errorf("unmarshal params: %w", err)
		}
		a.ScenarioIDs = append(a.ScenarioIDs, scenarioID)
		result = append(result, &a)
	}
	return result, nil
}

func (r *Repository) DeleteAction(ctx context.Context, actionID string) error {
	_, err := r.DB.ExecContext(ctx, `DELETE FROM actions WHERE id=`+r.Dialect.Placeholder(0), actionID)
	return err
}

// ============================================================
//  Action-Scenario Association
// ============================================================

func (r *Repository) AssociateActionWithScenario(ctx context.Context, actionID, scenarioID string) error {
	sql := fmt.Sprintf(`INSERT INTO action_scenarios (action_id, scenario_id) VALUES (%s, %s) %s`,
		r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.OnConflictDoNothing())
	_, err := r.DB.ExecContext(ctx, sql, actionID, scenarioID)
	if err != nil {
		return fmt.Errorf("associate action with scenario: %w", err)
	}
	return nil
}

func (r *Repository) DissociateActionFromScenario(ctx context.Context, actionID, scenarioID string) error {
	_, err := r.DB.ExecContext(ctx,
		`DELETE FROM action_scenarios WHERE action_id=`+r.Dialect.Placeholder(0)+` AND scenario_id=`+r.Dialect.Placeholder(1),
		actionID, scenarioID)
	return err
}

func (r *Repository) ListActionScenarios(ctx context.Context, actionID string) ([]string, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT scenario_id FROM action_scenarios WHERE action_id=`+r.Dialect.Placeholder(0), actionID)
	if err != nil {
		return nil, fmt.Errorf("query action scenarios: %w", err)
	}
	defer rows.Close()

	var result []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, fmt.Errorf("scan scenario_id: %w", err)
		}
		result = append(result, s)
	}
	return result, nil
}

func (r *Repository) ListScenarioActionIDs(ctx context.Context, scenarioID string) ([]string, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT action_id FROM action_scenarios WHERE scenario_id=`+r.Dialect.Placeholder(0), scenarioID)
	if err != nil {
		return nil, fmt.Errorf("query scenario actions: %w", err)
	}
	defer rows.Close()

	var result []string
	for rows.Next() {
		var actionID string
		if err := rows.Scan(&actionID); err != nil {
			return nil, fmt.Errorf("scan action_id: %w", err)
		}
		result = append(result, actionID)
	}
	return result, nil
}
