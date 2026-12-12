-- 256: 渠道监控 provider 白名单同时包含 qoder 与 ollama_cloud。
-- 新库按文件名顺序执行时，244_qoder 在 243_ollama_cloud 之后重建 CHECK，
-- 会丢掉 ollama_cloud；这里统一收敛为两者并集。已含两者时跳过，零 DML。
DO $$
DECLARE
    def TEXT;
BEGIN
    SELECT pg_get_constraintdef(c.oid) INTO def
      FROM pg_constraint c JOIN pg_class t ON t.oid = c.conrelid
     WHERE t.relname = 'channel_monitors' AND c.conname = 'channel_monitors_provider_check';

    IF def IS NULL OR position('ollama_cloud' IN def) = 0 OR position('qoder' IN def) = 0 THEN
        ALTER TABLE channel_monitors DROP CONSTRAINT IF EXISTS channel_monitors_provider_check;
        ALTER TABLE channel_monitors ADD CONSTRAINT channel_monitors_provider_check
            CHECK (provider IN ('openai', 'anthropic', 'gemini', 'grok', 'qoder',
                                'antigravity', 'kimi', 'zhipu', 'deepseek', 'minimax', 'opencode_go',
                                'ollama_cloud'));
    END IF;

    SELECT pg_get_constraintdef(c.oid) INTO def
      FROM pg_constraint c JOIN pg_class t ON t.oid = c.conrelid
     WHERE t.relname = 'channel_monitor_request_templates'
       AND c.conname = 'channel_monitor_request_templates_provider_check';

    IF def IS NULL OR position('ollama_cloud' IN def) = 0 OR position('qoder' IN def) = 0 THEN
        ALTER TABLE channel_monitor_request_templates
            DROP CONSTRAINT IF EXISTS channel_monitor_request_templates_provider_check;
        ALTER TABLE channel_monitor_request_templates
            ADD CONSTRAINT channel_monitor_request_templates_provider_check
            CHECK (provider IN ('openai', 'anthropic', 'gemini', 'grok', 'qoder',
                                'antigravity', 'kimi', 'zhipu', 'deepseek', 'minimax', 'opencode_go',
                                'ollama_cloud'));
    END IF;
END $$;
