export default {
  groupDetail: {
    health: {
      column: '健康',
      throughput: '吞吐 (Token/s 与 QPS)',
      errorTrend: '错误趋势',
      recentErrors: '最近错误（共 {total} 条）',
      noErrors: '该时间段内没有错误',
      loadFailed: '健康数据加载失败',
      requests: '请求数',
      failed: '失败 {count}',
      errorRate: '错误率',
      upstreamRate: '上游错误率 {rate}',
      ttft: '首字时间 P50',
      duration: '总耗时 P50',
      outputTps: '单请求输出 TPS P50',
      tokenTps: '分组吞吐 Token/s',
      peak: '峰值 {value}',
      slaErrors: '错误',
      businessLimited: '业务限制'
    },
    verdict: {
      idle: '该时间段内没有请求',
      healthy: '运行正常：错误率低于 1%',
      warning: '需要关注：错误率达到 1% 以上',
      critical: '存在问题：错误率达到 5% 以上，或没有可用账号'
    },
    tabs: { health: '健康与错误', accounts: '账号', usage: '用量构成' },
    facts: { available: '可用账号', avgScore: '平均评分', concurrency: '并发' },
    columns: {
      time: '时间', statusCode: '状态码', account: '账号', model: '模型', message: '错误信息', state: '状态',
      score: '评分', concurrency: '并发', lastUsed: '最后使用', actions: '操作', requests: '请求数',
      share: '占比', tokens: 'Token', cost: '费用', errorRate: '上游错误率', ttft: '首字 P50', tps: '输出 TPS', user: '用户'
    },
    state: {
      available: '可用', rate_limited: '限流', overloaded: '过载', cooling: '冷却中', quota_exceeded: '超额',
      expired: '已过期', paused: '暂停调度', error: '错误', disabled: '已停用'
    },
    accounts: {
      empty: '该分组没有账号', truncated: '仅显示前 {shown} 个，共 {total} 个', until: '至 {time}',
      pause: '暂停调度', resume: '恢复调度', test: '测试', loadFailed: '账号加载失败', actionFailed: '操作失败'
    },
    usage: {
      accounts: '账号贡献', models: '模型构成', users: '用户排行（前 10）',
      byDay: '以下数据按自然日统计：{start} 至 {end}', loadFailed: '用量数据加载失败'
    },
    noData: '暂无数据'
  }
}
