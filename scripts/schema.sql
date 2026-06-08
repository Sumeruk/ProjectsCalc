CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS projects (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('planning', 'active', 'completed', 'archived')),
    total_cost numeric(14,2) NOT NULL DEFAULT 0,
    total_revenue numeric(14,2) NOT NULL DEFAULT 0,
    margin numeric(8,2) NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS stages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name text NOT NULL,
    start_date date NOT NULL,
    end_date date NOT NULL,
    duration_days integer NOT NULL CHECK (duration_days > 0),
    CHECK (end_date >= start_date)
);

CREATE TABLE IF NOT EXISTS resources (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    role text NOT NULL,
    cost_per_day numeric(14,2) NOT NULL CHECK (cost_per_day >= 0),
    billing_rate_per_day numeric(14,2) NOT NULL CHECK (billing_rate_per_day >= 0)
);

CREATE TABLE IF NOT EXISTS project_resources (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    resource_id uuid NOT NULL REFERENCES resources(id),
    workload_percentage numeric(5,2) NOT NULL CHECK (workload_percentage >= 0 AND workload_percentage <= 100),
    effective_cost_per_day numeric(14,2) NOT NULL,
    effective_billing_rate_per_day numeric(14,2) NOT NULL,
    UNIQUE(project_id, resource_id)
);

CREATE TABLE IF NOT EXISTS project_access (
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id uuid NOT NULL,
    role text NOT NULL CHECK (role IN ('reader', 'editor', 'owner')),
    PRIMARY KEY(project_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_project_access_user_id ON project_access(user_id);
CREATE INDEX IF NOT EXISTS idx_stages_project_id ON stages(project_id);
CREATE INDEX IF NOT EXISTS idx_project_resources_project_id ON project_resources(project_id);

INSERT INTO resources (id, name, role, cost_per_day, billing_rate_per_day) VALUES
    ('aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'Anna Petrova', 'Backend developer', 18000, 30000),
    ('bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'Ivan Smirnov', 'Analyst', 14000, 24000),
    ('cccccccc-cccc-cccc-cccc-cccccccccccc', 'Maria Sokolova', 'Project manager', 20000, 35000)
ON CONFLICT (id) DO NOTHING;
