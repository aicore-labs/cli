import { serve } from '@aicore-labs/node-sdk'
import type { Context } from '@aicore-labs/node-sdk'

// The host injects manifest settings marked with `env` as process variables.
const greeting = process.env.EXT_GREETING ?? 'Hello'

const server = serve({
  handlers: {
    echo: (_ctx: Context, params: unknown) => params,
    hello: (ctx: Context, params: unknown) => {
      const input = (params ?? {}) as { name?: unknown }
      const name = typeof input.name === 'string' && input.name !== '' ? input.name : 'world'
      ctx.progress({ percent: 50, message: 'composing greeting', stage: 'hello' })
      const message = `${greeting}, ${name}!`
      // bridge.events in manifest.json allow-lists this notification.
      server.notify('hello.done', { message })
      return { message }
    },
  },
})
