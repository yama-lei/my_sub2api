export default {
  groupDetail: {
    health: {
      column: 'Health',
      throughput: 'Throughput (tokens/s and QPS)',
      errorTrend: 'Error trend',
      recentErrors: 'Recent errors ({total} total)',
      noErrors: 'No errors in this period',
      loadFailed: 'Failed to load health data',
      requests: 'Requests',
      failed: '{count} failed',
      errorRate: 'Error rate',
      upstreamRate: 'Upstream {rate}',
      ttft: 'TTFT P50',
      duration: 'Duration P50',
      outputTps: 'Output TPS per request P50',
      tokenTps: 'Group tokens/s',
      peak: 'Peak {value}',
      slaErrors: 'Errors',
      businessLimited: 'Business limited'
    },
    verdict: {
      idle: 'No requests in this period',
      healthy: 'Healthy: error rate below 1%',
      warning: 'Needs attention: error rate of 1% or more',
      critical: 'Problem: error rate of 5% or more, or no available account'
    },
    tabs: { health: 'Health & errors', accounts: 'Accounts', usage: 'Usage breakdown' },
    facts: { available: 'Available accounts', avgScore: 'Average score', concurrency: 'Concurrency' },
    columns: {
      time: 'Time', statusCode: 'Status', account: 'Account', model: 'Model', message: 'Message', state: 'State',
      score: 'Score', concurrency: 'Concurrency', lastUsed: 'Last used', actions: 'Actions', requests: 'Requests',
      share: 'Share', tokens: 'Tokens', cost: 'Cost', errorRate: 'Upstream errors', ttft: 'TTFT P50', tps: 'Output TPS', user: 'User'
    },
    state: {
      available: 'Available', rate_limited: 'Rate limited', overloaded: 'Overloaded', cooling: 'Cooling down',
      quota_exceeded: 'Quota exceeded', expired: 'Expired', paused: 'Paused', error: 'Error', disabled: 'Disabled'
    },
    accounts: {
      empty: 'No accounts in this group', truncated: 'Showing {shown} of {total}', until: 'until {time}',
      pause: 'Pause', resume: 'Resume', test: 'Test', loadFailed: 'Failed to load accounts', actionFailed: 'Action failed'
    },
    usage: {
      accounts: 'Account contribution', models: 'Model mix', users: 'Top 10 users',
      byDay: 'The data below covers whole days: {start} to {end}', loadFailed: 'Failed to load usage data'
    },
    noData: 'No data'
  }
}
