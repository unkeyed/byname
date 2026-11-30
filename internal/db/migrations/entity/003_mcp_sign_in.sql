ALTER TABLE instance_settings
    DROP CONSTRAINT mcp_server_token_needs_url,
    DROP COLUMN mcp_server_token,
    ADD COLUMN mcp_server_auth text,
    ADD CONSTRAINT mcp_server_auth_needs_url CHECK (mcp_server_auth IS NULL OR mcp_server_url IS NOT NULL);
