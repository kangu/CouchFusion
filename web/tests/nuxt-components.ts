import { config, RouterLinkStub } from '@vue/test-utils'
import DevEventLog from '../components/dev/DevEventLog.vue'

// Vue Test Utils mounts components outside Nuxt's automatic registration.
config.global.components.NuxtLink = RouterLinkStub
config.global.components.DevEventLog = DevEventLog
