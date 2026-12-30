package common

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
//  Rule CRUD
// ============================================================

func (r *Repository) SaveRule(ctx context.Context, rule *model.RuleDef) error {
	def := MustMarshal(rule)
	now := time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO rules (id, name, enabled, channel_id, definition, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s)
		ON CONFLICT(id) DO UPDATE SET
			name=EXCLUDED.name, enabled=EXCLUDED.enabled, channel_id=EXCLUDED.channel_id,
			definition=EXCLUDED.definition, updated_at=EXCLUDED.updated_at`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6)),
		rule.ID, rule.Name, rule.Enabled, rule.ChannelID, def, now, now,
	)
	if err != nil {
		return fmt.Errorf("save rule: %w", err)
	}
	return nil
}

func (r *Repository) GetRule(ctx context.Context, ruleID string) (*model.RuleDef, error) {
	var def string
	err := r.DB.QueryRowContext(ctx,
		`SELECT definition FROM rules WHERE id=`+r.Dialect.Placeholder(0), ruleID).Scan(&def)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("rule %s not found", ruleID)
	}
	if err != nil {
		return nil, fmt.Errorf("query rule: %w", err)
	}
	var rule model.RuleDef
	if err := json.Unmarshal([]byte(def), &rule); err != nil {
		return nil, fmt.Errorf("unmarshal rule: %w", err)
	}
	return &rule, nil
}

func (r *Repository) ListRules(ctx context.Context) ([]*model.RuleDef, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT definition FROM rules ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("query rules: %w", err)
	}
	defer rows.Close()

	var result []*model.RuleDef
	for rows.Next() {
		var def string
		if err := rows.Scan(&def); err != nil {
			return nil, fmt.Errorf("scan rule: %w", err)
		}
		var rule model.RuleDef
		if err := json.Unmarshal([]byte(def), &rule); err != nil {
			continue
		}
		result = append(result, &rule)
	}
	return result, nil
}

// ListRulesByScenario 查询场景关联的所有规则
func (r *Repository) ListRulesByScenario(ctx context.Context, scenarioID string) ([]*model.RuleDef, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT r.definition FROM rules r JOIN rule_scenarios rs ON r.id = rs.rule_id WHERE rs.scenario_id=`+r.Dialect.Placeholder(0)+` ORDER BY r.created_at`, scenarioID)
	if err != nil {
		return nil, fmt.Errorf("query rules by scenario: %w", err)
	}
	defer rows.Close()

	var result []*model.RuleDef
	for rows.Next() {
		var def string
		if err := rows.Scan(&def); err != nil {
			return nil, fmt.Errorf("scan rule: %w", err)
		}
		var r model.RuleDef
		if err := json.Unmarshal([]byte(def), &r); err != nil {
			continue
		}
		r.ScenarioIDs = append(r.ScenarioIDs, scenarioID)
		result = append(result, &r)
	}
	return result, nil
}

func (r *Repository) DeleteRule(ctx context.Context, ruleID string) error {
	res, err := r.DB.ExecContext(ctx, `DELETE FROM rules WHERE id=`+r.Dialect.Placeholder(0), ruleID)
	if err != nil {
		return fmt.Errorf("delete rule: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("rule %s not found", ruleID)
	}
	return nil
}

// ============================================================
//  Rule-Scenario Association
// ============================================================

func (r *Repository) AssociateRuleWithScenario(ctx context.Context, ruleID, scenarioID string) error {
	sql := fmt.Sprintf(`INSERT INTO rule_scenarios (rule_id, scenario_id) VALUES (%s, %s) %s`,
		r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.OnConflictDoNothing())
	_, err := r.DB.ExecContext(ctx, sql, ruleID, scenarioID)
	if err != nil {
		return fmt.Errorf("associate rule with scenario: %w", err)
	}
	return nil
}

func (r *Repository) DissociateRuleFromScenario(ctx context.Context, ruleID, scenarioID string) error {
	_, err := r.DB.ExecContext(ctx,
		`DELETE FROM rule_scenarios WHERE rule_id=`+r.Dialect.Placeholder(0)+` AND scenario_id=`+r.Dialect.Placeholder(1),
		ruleID, scenarioID)
	if err != nil {
		return fmt.Errorf("dissociate rule: %w", err)
	}
	return nil
}

func (r *Repository) ListRuleScenarios(ctx context.Context, ruleID string) ([]string, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT scenario_id FROM rule_scenarios WHERE rule_id=`+r.Dialect.Placeholder(0), ruleID)
	if err != nil {
		return nil, fmt.Errorf("query rule scenarios: %w", err)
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

func (r *Repository) ListScenarioRuleIDs(ctx context.Context, scenarioID string) ([]string, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT rule_id FROM rule_scenarios WHERE scenario_id=`+r.Dialect.Placeholder(0), scenarioID)
	if err != nil {
		return nil, fmt.Errorf("query scenario rules: %w", err)
	}
	defer rows.Close()

	var result []string
	for rows.Next() {
		var ruleID string
		if err := rows.Scan(&ruleID); err != nil {
			return nil, fmt.Errorf("scan rule_id: %w", err)
		}
		result = append(result, ruleID)
	}
	return result, nil
}
