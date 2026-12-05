-- Allow scope='connect' in mcp_oauth_grants for App Connect OAuth (isolated from management MCP).
ALTER TABLE mcp_oauth_grants
    DROP CONSTRAINT IF EXISTS mcp_oauth_grants_scope_check;

ALTER TABLE mcp_oauth_grants
    ADD CONSTRAINT mcp_oauth_grants_scope_check CHECK (scope IN ('user', 'admin', 'connect'));
