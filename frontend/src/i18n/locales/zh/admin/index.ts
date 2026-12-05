import overview from './overview'
import groupDetail from './groupDetail'
import channels from './channels'
import accounts from './accounts'
import resources from './resources'
import ops from './ops'
import settings from './settings'
import audit from './audit'
import promptAudit from './promptAudit'
import plugins from './plugins'
import qoderUsage from './qoderUsage'

export default {
  ...overview,
  ...groupDetail,
  ...channels,
  ...accounts,
  ...resources,
  ...ops,
  ...settings,
  ...audit,
  ...promptAudit,
  ...plugins,
  ...qoderUsage,
}
