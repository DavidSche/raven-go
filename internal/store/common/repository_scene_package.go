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
//  ScenePackage CRUD
// ============================================================

func (r *Repository) SaveScenePackage(ctx context.Context, pkg *model.ScenePackageRecord) error {
	manifestJSON := MustMarshal(pkg.Manifest)
	tagsJSON := MustMarshal(pkg.Tags)
	now := time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO scene_packages (id, pkg_id, name, version, schema_version, description, category, thumbnail, author, tags, manifest, status, file_path, checksum, is_builtin, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)
		ON CONFLICT(pkg_id, version) DO UPDATE SET
			name=EXCLUDED.name, schema_version=EXCLUDED.schema_version, description=EXCLUDED.description,
			category=EXCLUDED.category, thumbnail=EXCLUDED.thumbnail, author=EXCLUDED.author,
			tags=EXCLUDED.tags, manifest=EXCLUDED.manifest, status=EXCLUDED.status, file_path=EXCLUDED.file_path,
			checksum=EXCLUDED.checksum, is_builtin=EXCLUDED.is_builtin, updated_at=EXCLUDED.updated_at`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9), r.Dialect.Placeholder(10), r.Dialect.Placeholder(11),
			r.Dialect.Placeholder(12), r.Dialect.Placeholder(13), r.Dialect.Placeholder(14),
			r.Dialect.Placeholder(15), r.Dialect.Placeholder(16)),
		pkg.ID, pkg.PkgID, pkg.Name, pkg.Version, pkg.SchemaVersion, pkg.Description,
		pkg.Category, pkg.Thumbnail, pkg.Author, string(tagsJSON), string(manifestJSON),
		pkg.Status, pkg.FilePath, pkg.Checksum, pkg.IsBuiltin, now, now,
	)
	if err != nil {
		return fmt.Errorf("save scene package: %w", err)
	}
	return nil
}

func (r *Repository) ListScenePackages(ctx context.Context) ([]*model.ScenePackageRecord, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT id, pkg_id, name, version, schema_version, description, category, thumbnail, author, tags, manifest, status, file_path, checksum, is_builtin, created_at, updated_at FROM scene_packages ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list scene packages: %w", err)
	}
	defer rows.Close()

	var items []*model.ScenePackageRecord
	for rows.Next() {
		pkg, err := r.scanScenePackageRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, pkg)
	}
	return items, rows.Err()
}

// ListScenePackageVersions 列出指定 pkg_id 的所有版本（按版本号降序）。
// 用于 P1-1 场景包版本管理与回滚功能。
func (r *Repository) ListScenePackageVersions(ctx context.Context, pkgID string) ([]*model.ScenePackageRecord, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, pkg_id, name, version, schema_version, description, category, thumbnail, author, tags, manifest, status, file_path, checksum, is_builtin, created_at, updated_at
		FROM scene_packages WHERE pkg_id=`+r.Dialect.Placeholder(0)+`
		ORDER BY created_at DESC`, pkgID)
	if err != nil {
		return nil, fmt.Errorf("list scene package versions: %w", err)
	}
	defer rows.Close()

	var items []*model.ScenePackageRecord
	for rows.Next() {
		pkg, err := r.scanScenePackageRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, pkg)
	}
	return items, rows.Err()
}

func (r *Repository) scanScenePackageRow(rows *sql.Rows) (*model.ScenePackageRecord, error) {
	var pkg model.ScenePackageRecord
	var manifestJSON, tagsJSON string
	var pkgCa, pkgUa interface{}
	if err := rows.Scan(&pkg.ID, &pkg.PkgID, &pkg.Name, &pkg.Version, &pkg.SchemaVersion,
		&pkg.Description, &pkg.Category, &pkg.Thumbnail, &pkg.Author,
		&tagsJSON, &manifestJSON, &pkg.Status, &pkg.FilePath, &pkg.Checksum,
		&pkg.IsBuiltin, &pkgCa, &pkgUa); err != nil {
		return nil, fmt.Errorf("scan scene package: %w", err)
	}
	pkg.Manifest = json.RawMessage(manifestJSON)
	if err := MustUnmarshal(tagsJSON, &pkg.Tags); err != nil {
		return nil, fmt.Errorf("unmarshal tagsJSON: %w", err)
	}
	pkg.CreatedAt = r.scanTime(pkgCa)
	pkg.UpdatedAt = r.scanTime(pkgUa)
	return &pkg, nil
}

// ============================================================
//  ScenePackage CRUD (continued)
// ============================================================

func (r *Repository) GetScenePackage(ctx context.Context, id string) (*model.ScenePackageRecord, error) {
	row := r.DB.QueryRowContext(ctx,
		`SELECT id, pkg_id, name, version, schema_version, description, category, thumbnail, author, tags, manifest, status, file_path, checksum, is_builtin, created_at, updated_at
		FROM scene_packages WHERE id=`+r.Dialect.Placeholder(0), id)
	return r.scanScenePackageRowQuery(row)
}

func (r *Repository) GetScenePackageByPkgID(ctx context.Context, pkgID, version string) (*model.ScenePackageRecord, error) {
	row := r.DB.QueryRowContext(ctx,
		`SELECT id, pkg_id, name, version, schema_version, description, category, thumbnail, author, tags, manifest, status, file_path, checksum, is_builtin, created_at, updated_at
		FROM scene_packages WHERE pkg_id=`+r.Dialect.Placeholder(0)+` AND version=`+r.Dialect.Placeholder(1), pkgID, version)
	return r.scanScenePackageRowQuery(row)
}

// PatchScenePackageStatus 仅更新 status + updated_at
func (r *Repository) PatchScenePackageStatus(ctx context.Context, id, status string) error {
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE scene_packages SET status=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2)),
		status, now, id,
	)
	if err != nil {
		return fmt.Errorf("patch scene package status: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("scene package %s not found", id)
	}
	return nil
}

func (r *Repository) DeleteScenePackage(ctx context.Context, id string) error {
	res, err := r.DB.ExecContext(ctx, `DELETE FROM scene_packages WHERE id=`+r.Dialect.Placeholder(0), id)
	if err != nil {
		return fmt.Errorf("delete scene package: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("scene package %s not found", id)
	}
	return nil
}

func (r *Repository) scanScenePackageRowQuery(row *sql.Row) (*model.ScenePackageRecord, error) {
	var pkg model.ScenePackageRecord
	var manifestJSON, tagsJSON string
	var pkgQCa, pkgQUa interface{}
	err := row.Scan(&pkg.ID, &pkg.PkgID, &pkg.Name, &pkg.Version, &pkg.SchemaVersion,
		&pkg.Description, &pkg.Category, &pkg.Thumbnail, &pkg.Author,
		&tagsJSON, &manifestJSON, &pkg.Status, &pkg.FilePath, &pkg.Checksum,
		&pkg.IsBuiltin, &pkgQCa, &pkgQUa)
	if err != nil {
		return nil, fmt.Errorf("scan scene package: %w", err)
	}
	pkg.Manifest = json.RawMessage(manifestJSON)
	if err := MustUnmarshal(tagsJSON, &pkg.Tags); err != nil {
		return nil, fmt.Errorf("unmarshal tagsJSON: %w", err)
	}
	pkg.CreatedAt = r.scanTime(pkgQCa)
	pkg.UpdatedAt = r.scanTime(pkgQUa)
	return &pkg, nil
}
