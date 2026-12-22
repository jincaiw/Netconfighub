import { defineConfig } from '@playwright/test'
import { randomBytes } from 'node:crypto'

const embedded = process.env.NCH_E2E_EMBEDDED === '1'
const origin = 'http://127.0.0.1:18080'
const password = process.env.NCH_E2E_PASSWORD || randomBytes(20).toString('hex')
process.env.NCH_E2E_PASSWORD = password
export default defineConfig({
  testDir: './e2e',
  workers: 1,
  timeout: 30000,
  retries: 0,
  use: {
    channel: process.env.NCH_E2E_CHANNEL || undefined,
    baseURL: embedded ? origin : 'http://127.0.0.1:13100',
    trace: 'retain-on-failure',
    locale: 'zh-CN',
    timezoneId: 'Asia/Shanghai',
  },
  webServer: [
    {
      command: 'sh e2e/start-api.sh',
      env: { NCH_ADMIN_PASSWORD: password },
      url: origin + '/api/v1/health',
      reuseExistingServer: false,
      gracefulShutdown: { signal: 'SIGTERM', timeout: 10000 },
      timeout: 90000,
    },
    ...(embedded
      ? []
      : [
          {
            command:
              'NCH_API_PROXY_TARGET=' +
              origin +
              ' npm run dev -- --host 127.0.0.1 --port 13100 --strictPort',
            port: 13100,
            reuseExistingServer: false,
            timeout: 30000,
          },
        ]),
  ],
})
