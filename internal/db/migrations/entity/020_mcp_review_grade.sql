-- If retention removes the approved grade, the worker must stop before spending.
ALTER TABLE job_run ADD COLUMN mcp_grade_id bigint REFERENCES mcp_grade (id) ON DELETE SET NULL;
