package postgres

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"project-budget-service/internal/domain"
)

type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

func (s *Store) CreateProject(ctx context.Context, in domain.CreateProject) (*domain.Project, error) {
	projectID := domain.NewProjectID()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, internalError("cannot start transaction", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO projects (id, name, description, status) VALUES ($1, $2, $3, $4)`,
		projectID, in.Name, in.Description, domain.StatusPlanning); err != nil {
		return nil, internalError("cannot create project", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO project_access (project_id, user_id, role) VALUES ($1, $2, $3)`,
		projectID, in.OwnerID, domain.RoleOwner); err != nil {
		return nil, internalError("cannot grant owner access", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, internalError("cannot commit project creation", err)
	}
	return s.GetProject(ctx, projectID)
}

func (s *Store) ListProjects(ctx context.Context, userID domain.UserID) ([]domain.Project, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.name, p.description, p.status, p.total_cost, p.total_revenue, p.margin
		FROM projects p
		JOIN project_access a ON a.project_id = p.id
		WHERE a.user_id = $1
		ORDER BY p.created_at DESC`, userID)
	if err != nil {
		return nil, internalError("cannot list projects", err)
	}
	defer rows.Close()

	var result []domain.Project
	for rows.Next() {
		project, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, *project)
	}
	if err := rows.Err(); err != nil {
		return nil, internalError("cannot read projects", err)
	}
	return result, nil
}

func (s *Store) GetProject(ctx context.Context, projectID domain.ProjectID) (*domain.Project, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, description, status, total_cost, total_revenue, margin
		FROM projects WHERE id = $1`, projectID)
	return scanProject(row)
}

func (s *Store) UpdateProject(ctx context.Context, projectID domain.ProjectID, in domain.UpdateProject) (*domain.Project, error) {
	current, err := s.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	name := current.Name
	description := current.Description
	status := current.Status
	if in.Name != nil {
		name = *in.Name
	}
	if in.Description != nil {
		description = *in.Description
	}
	if in.Status != nil {
		status = *in.Status
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE projects SET name = $1, description = $2, status = $3 WHERE id = $4`,
		name, description, status, projectID); err != nil {
		return nil, internalError("cannot update project", err)
	}
	return s.GetProject(ctx, projectID)
}

func (s *Store) DeleteProject(ctx context.Context, projectID domain.ProjectID) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE id = $1`, projectID)
	return checkChanged(result, err, "project not found", "cannot delete project")
}

func (s *Store) CreateStage(ctx context.Context, in domain.CreateStage) (*domain.Stage, error) {
	duration, err := domain.DurationDays(in.StartDate, in.EndDate)
	if err != nil {
		return nil, err
	}
	stageID := domain.NewStageID()
	row := s.db.QueryRowContext(ctx, `
		INSERT INTO stages (id, project_id, name, start_date, end_date, duration_days)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, project_id, name, start_date, end_date, duration_days`,
		stageID, in.ProjectID, in.Name, in.StartDate.Time(), in.EndDate.Time(), duration)
	stage, err := scanStage(row)
	if err != nil {
		return nil, err
	}
	_ = s.RecalculateProjectBudget(ctx, in.ProjectID)
	return stage, nil
}

func (s *Store) UpdateStage(ctx context.Context, in domain.UpdateStage) (*domain.Stage, error) {
	duration, err := domain.DurationDays(in.StartDate, in.EndDate)
	if err != nil {
		return nil, err
	}
	row := s.db.QueryRowContext(ctx, `
		UPDATE stages SET start_date = $1, end_date = $2, duration_days = $3
		WHERE project_id = $4 AND id = $5
		RETURNING id, project_id, name, start_date, end_date, duration_days`,
		in.StartDate.Time(), in.EndDate.Time(), duration, in.ProjectID, in.StageID)
	stage, err := scanStage(row)
	if err != nil {
		return nil, err
	}
	_ = s.RecalculateProjectBudget(ctx, in.ProjectID)
	return stage, nil
}

func (s *Store) DeleteStage(ctx context.Context, projectID domain.ProjectID, stageID domain.StageID) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM stages WHERE project_id = $1 AND id = $2`, projectID, stageID)
	if err := checkChanged(result, err, "stage not found", "cannot delete stage"); err != nil {
		return err
	}
	_ = s.RecalculateProjectBudget(ctx, projectID)
	return nil
}

func (s *Store) ListResources(ctx context.Context) ([]domain.Resource, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, role, cost_per_day, billing_rate_per_day
		FROM resources ORDER BY name`)
	if err != nil {
		return nil, internalError("cannot list resources", err)
	}
	defer rows.Close()

	var result []domain.Resource
	for rows.Next() {
		var resource domain.Resource
		if err := rows.Scan(&resource.ID, &resource.Name, &resource.Role, &resource.CostPerDay, &resource.BillingRatePerDay); err != nil {
			return nil, internalError("cannot read resource", err)
		}
		result = append(result, resource)
	}
	if err := rows.Err(); err != nil {
		return nil, internalError("cannot read resources", err)
	}
	return result, nil
}

func (s *Store) AddProjectResource(ctx context.Context, in domain.AddProjectResource) (*domain.ProjectResource, error) {
	id := domain.NewProjectResourceID()
	row := s.db.QueryRowContext(ctx, `
		INSERT INTO project_resources (
			id, project_id, resource_id, workload_percentage,
			effective_cost_per_day, effective_billing_rate_per_day
		)
		SELECT $1, $2, r.id, $3, r.cost_per_day * ($3 / 100.0), r.billing_rate_per_day * ($3 / 100.0)
		FROM resources r WHERE r.id = $4
		RETURNING id, project_id, resource_id, workload_percentage, effective_cost_per_day, effective_billing_rate_per_day`,
		id, in.ProjectID, in.WorkloadPercentage, in.ResourceID)
	res, err := s.scanProjectResource(ctx, row)
	if err != nil {
		return nil, err
	}
	_ = s.RecalculateProjectBudget(ctx, in.ProjectID)
	return res, nil
}

func (s *Store) ListProjectResources(ctx context.Context, projectID domain.ProjectID) ([]domain.ProjectResource, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT pr.id, pr.project_id, pr.resource_id, r.name, pr.workload_percentage,
		       pr.effective_cost_per_day, pr.effective_billing_rate_per_day
		FROM project_resources pr
		JOIN resources r ON r.id = pr.resource_id
		WHERE pr.project_id = $1
		ORDER BY r.name`, projectID)
	if err != nil {
		return nil, internalError("cannot list project resources", err)
	}
	defer rows.Close()

	var result []domain.ProjectResource
	for rows.Next() {
		resource, err := scanProjectResourceRow(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, *resource)
	}
	return result, rows.Err()
}

func (s *Store) UpdateProjectResourceWorkload(ctx context.Context, projectID domain.ProjectID, resourceID domain.ResourceID, workload float64) (*domain.ProjectResource, error) {
	row := s.db.QueryRowContext(ctx, `
		UPDATE project_resources pr
		SET workload_percentage = $1,
		    effective_cost_per_day = r.cost_per_day * ($1 / 100.0),
		    effective_billing_rate_per_day = r.billing_rate_per_day * ($1 / 100.0)
		FROM resources r
		WHERE pr.resource_id = r.id AND pr.project_id = $2 AND pr.resource_id = $3
		RETURNING pr.id, pr.project_id, pr.resource_id, pr.workload_percentage,
		          pr.effective_cost_per_day, pr.effective_billing_rate_per_day`,
		workload, projectID, resourceID)
	res, err := s.scanProjectResource(ctx, row)
	if err != nil {
		return nil, err
	}
	_ = s.RecalculateProjectBudget(ctx, projectID)
	return res, nil
}

func (s *Store) DeleteProjectResource(ctx context.Context, projectID domain.ProjectID, resourceID domain.ResourceID) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM project_resources WHERE project_id = $1 AND resource_id = $2`, projectID, resourceID)
	if err := checkChanged(result, err, "project resource not found", "cannot delete project resource"); err != nil {
		return err
	}
	_ = s.RecalculateProjectBudget(ctx, projectID)
	return nil
}

func (s *Store) GrantAccess(ctx context.Context, projectID domain.ProjectID, access domain.ProjectAccess) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO project_access (project_id, user_id, role)
		VALUES ($1, $2, $3)
		ON CONFLICT (project_id, user_id) DO UPDATE SET role = EXCLUDED.role`,
		projectID, access.UserID, access.Role)
	if err != nil {
		return internalError("cannot grant project access", err)
	}
	return nil
}

func (s *Store) RevokeAccess(ctx context.Context, projectID domain.ProjectID, userID domain.UserID) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM project_access WHERE project_id = $1 AND user_id = $2`, projectID, userID)
	return checkChanged(result, err, "project access not found", "cannot revoke project access")
}

func (s *Store) GetAccessRole(ctx context.Context, projectID domain.ProjectID, userID domain.UserID) (domain.AccessRole, error) {
	var role domain.AccessRole
	err := s.db.QueryRowContext(ctx, `SELECT role FROM project_access WHERE project_id = $1 AND user_id = $2`, projectID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.NewForbiddenError("project is not visible for this user")
	}
	if err != nil {
		return "", internalError("cannot read project access", err)
	}
	return role, nil
}

func (s *Store) RecalculateProjectBudget(ctx context.Context, projectID domain.ProjectID) error {
	_, err := s.db.ExecContext(ctx, `
		WITH days AS (
			SELECT COALESCE(SUM(duration_days), 0)::numeric AS total_days
			FROM stages WHERE project_id = $1
		), rates AS (
			SELECT COALESCE(SUM(effective_cost_per_day), 0)::numeric AS cost_rate,
			       COALESCE(SUM(effective_billing_rate_per_day), 0)::numeric AS revenue_rate
			FROM project_resources WHERE project_id = $1
		), totals AS (
			SELECT days.total_days * rates.cost_rate AS total_cost,
			       days.total_days * rates.revenue_rate AS total_revenue
			FROM days, rates
		)
		UPDATE projects
		SET total_cost = totals.total_cost,
		    total_revenue = totals.total_revenue,
		    margin = CASE WHEN totals.total_revenue = 0 THEN 0
		                  ELSE ROUND(((totals.total_revenue - totals.total_cost) / totals.total_revenue) * 100, 2)
		             END
		FROM totals
	WHERE projects.id = $1`, projectID)
	if err != nil {
		return internalError("cannot recalculate project budget", err)
	}
	return nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanProject(row scanner) (*domain.Project, error) {
	var project domain.Project
	if err := row.Scan(&project.ID, &project.Name, &project.Description, &project.Status, &project.TotalCost, &project.TotalRevenue, &project.Margin); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.NewNotFoundError("project not found")
		}
		return nil, internalError("cannot read project", err)
	}
	return &project, nil
}

func scanStage(row scanner) (*domain.Stage, error) {
	var stage domain.Stage
	var start, end time.Time
	if err := row.Scan(&stage.ID, &stage.ProjectID, &stage.Name, &start, &end, &stage.DurationDays); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.NewNotFoundError("stage not found")
		}
		return nil, internalError("cannot read stage", err)
	}
	stage.StartDate = domain.NewDate(start)
	stage.EndDate = domain.NewDate(end)
	return &stage, nil
}

func (s *Store) scanProjectResource(ctx context.Context, row scanner) (*domain.ProjectResource, error) {
	var res domain.ProjectResource
	if err := row.Scan(&res.ID, &res.ProjectID, &res.ResourceID, &res.WorkloadPercentage, &res.EffectiveCostPerDay, &res.EffectiveBillingRatePerDay); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.NewNotFoundError("resource not found")
		}
		return nil, internalError("cannot read project resource", err)
	}
	err := s.db.QueryRowContext(ctx, `SELECT name FROM resources WHERE id = $1`, res.ResourceID).Scan(&res.ResourceName)
	if err != nil {
		return nil, internalError("cannot read resource name", err)
	}
	return &res, nil
}

func scanProjectResourceRow(row scanner) (*domain.ProjectResource, error) {
	var res domain.ProjectResource
	if err := row.Scan(&res.ID, &res.ProjectID, &res.ResourceID, &res.ResourceName, &res.WorkloadPercentage, &res.EffectiveCostPerDay, &res.EffectiveBillingRatePerDay); err != nil {
		return nil, internalError("cannot read project resource", err)
	}
	return &res, nil
}

func checkChanged(result sql.Result, err error, notFoundMessage, internalMessage string) error {
	if err != nil {
		return internalError(internalMessage, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return internalError(internalMessage, err)
	}
	if affected == 0 {
		return domain.NewNotFoundError(notFoundMessage)
	}
	return nil
}

func internalError(message string, err error) *domain.AppError {
	slog.Error("storage error", "message", message, "error", err)
	return domain.NewInternalError(message)
}
