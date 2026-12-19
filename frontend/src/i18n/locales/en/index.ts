import announcementMail from './announcementMail'
import rechargeBonus from './rechargeBonus'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import batchImage from './batchImage'
import admin from './admin'
import misc from './misc'
import quotaFeatures from './quotaFeatures'
import beginnerGuide from './beginnerGuide'
import planAppearance from './planAppearance'
import guideManager from './guideManager'
import tickets from './tickets'

export default {
  announcementMail,
  rechargeBonus,
  beginnerGuide,
  guideManager,
  tickets,
  planAppearance,
  quotaFeatures,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...batchImage,
  admin,
  ...misc,
}
