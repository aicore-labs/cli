// Static UI: no build step. `create --sdk-source local` copies the SDK build to
// ui/vendor/ (the full ESM build); the import below is a plain relative module import.
import { connect } from './vendor/index.js'

async function main() {
  const output = document.querySelector('#output')
  const ext = await connect()
  output.textContent = `${ext.context.extension.id} ready`

  // UI -> host -> process: the host forwards the call to the bridge method and
  // enforces process.bridge.methods (echo: timeoutMs 5000).
  const result = await ext.call('echo', { value: 'hi' })
  output.textContent = JSON.stringify(result, null, 2)

  window.addEventListener('pagehide', () => ext.dispose())
}

main().catch((error) => {
  const output = document.querySelector('#output')
  if (output) output.textContent = `error: ${error instanceof Error ? error.message : String(error)}`
})
