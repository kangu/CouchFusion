// Release checks use real local launchers with closed input and private homes.
// Never inherit credentials, the user's Git configuration or their provider settings.
import { spawn } from 'node:child_process'
import { join } from 'node:path'
import { once } from 'node:events'
import { createInterface } from 'node:readline'
import { chromium } from '@playwright/test'

export function environment(home) {
  return {
    PATH: process.env.PATH, HOME: home, USERPROFILE: home,
    SystemRoot: process.env.SystemRoot, TEMP: home, TMP: home,
    GIT_ALLOW_PROTOCOL: 'file', GIT_CONFIG_NOSYSTEM: '1', GIT_TERMINAL_PROMPT: '0',
    XDG_CONFIG_HOME: join(home, '.config'), XDG_CACHE_HOME: join(home, '.cache'),
  }
}

export function browser() {
  const executablePath = process.env.CF_TEST_CHROMIUM
  return chromium.launch(executablePath ? { executablePath } : {})
}

export async function launch(binary, home, env = environment(home)) {
  const child = spawn(binary, ['ui', '--no-open'], {
    cwd: home, env, stdio: ['ignore', 'pipe', 'pipe'],
  })
  const exited = once(child, 'exit')
  const lines = createInterface({ input: child.stdout })
  let output = ''
  child.stderr.on('data', chunk => { output += chunk })
  child.stdout.on('data', chunk => { output += chunk })
  const deadline = setTimeout(() => child.kill('SIGKILL'), 15_000)
  try {
    for await (const line of lines) {
      const match = line.match(/^CouchFusion UI: (http:\/\/127\.0\.0\.1:\d+\/\?token=\S+)$/)
      if (!match) continue
      return {
        url: match[1],
        output: () => output,
        async stop() {
          child.kill('SIGTERM')
          const timeout = setTimeout(() => child.kill('SIGKILL'), 15_000)
          try {
            const [code, signal] = await exited
            if (code !== 0 && !(process.platform === 'win32' && signal === 'SIGTERM')) {
              throw new Error('Launcher did not stop cleanly')
            }
          } finally {
            clearTimeout(timeout)
          }
        },
      }
    }
    throw new Error('Launcher did not print a loopback URL')
  } catch (error) {
    child.kill('SIGKILL')
    throw error
  } finally {
    clearTimeout(deadline)
    lines.close()
  }
}
