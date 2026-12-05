import { useEffect, useState } from 'react'
import { extension } from './extension'
import type { ExtensionClient } from './extension'
import './App.css'

type Phase = 'connecting' | 'standalone' | 'ready' | 'failed'

function App() {
  const [client, setClient] = useState<ExtensionClient>()
  const [phase, setPhase] = useState<Phase>('connecting')
  const [theme, setTheme] = useState('dark')
  const [count, setCount] = useState(0)
  const [notice, setNotice] = useState('')

  useEffect(() => {
    // A bare `npm run dev` page has no embedding host to handshake with.
    if (window.parent === window) {
      setPhase('standalone')
      return
    }
    let active = true
    let stopTheme: (() => void) | undefined
    extension()
      .then(async (ext) => {
        if (!active) return
        setClient(ext)
        setTheme(ext.theme)
        stopTheme = ext.onTheme(setTheme)
        setCount(Number((await ext.storage.get('count')) ?? 0))
        setPhase('ready')
      })
      .catch((cause: unknown) => {
        if (!active) return
        setNotice(cause instanceof Error ? cause.message : String(cause))
        setPhase('failed')
      })
    return () => {
      active = false
      stopTheme?.()
    }
  }, [])

  function report(cause: unknown) {
    setNotice(cause instanceof Error ? cause.message : String(cause))
  }

  async function increment() {
    if (!client) return
    const next = count + 1
    setCount(next)
    try {
      await client.storage.set('count', String(next))
    } catch (cause) {
      report(cause)
    }
  }

  async function notify() {
    try {
      await client?.notify({ title: 'Hello from your extension', body: `count is ${count}` })
    } catch (cause) {
      report(cause)
    }
  }

  async function popOut() {
    try {
      await client?.window.popout()
    } catch (cause) {
      report(cause)
    }
  }

  async function dock() {
    try {
      await client?.window.dock()
    } catch (cause) {
      report(cause)
    }
  }

  return (
    <main className="app">
      <h1>Extension</h1>
      {phase === 'connecting' && <p>Connecting to the host…</p>}
      {phase === 'standalone' && (
        <p className="app-note">
          This page only works inside Agent Studio. Add <code>ui.devUrl</code> to <code>manifest.json</code> and open
          the extension from the host.
        </p>
      )}
      {phase === 'failed' && <p className="app-note">connect() failed: {notice}</p>}
      {phase === 'ready' && client && (
        <>
          <dl>
            <dt>extension</dt>
            <dd>
              {client.context.extension.id}@{client.context.extension.version}
            </dd>
            <dt>host</dt>
            <dd>
              {client.context.host.version} ({client.context.host.locale})
            </dd>
            <dt>theme</dt>
            <dd>{theme}</dd>
          </dl>
          <div className="app-actions">
            <button onClick={increment}>count is {count}</button>
            <button onClick={notify}>notify</button>
            <button onClick={popOut}>pop out</button>
            <button onClick={dock}>dock</button>
          </div>
          {notice && <p className="app-note">{notice}</p>}
        </>
      )}
    </main>
  )
}

export default App
