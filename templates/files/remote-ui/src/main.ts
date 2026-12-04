import { connect } from '@aicore-labs/ui-sdk'

async function main(): Promise<void> {
  const ext = await connect()
  const status = document.querySelector<HTMLParagraphElement>('#status')
  if (status) status.textContent = `${ext.context.extension.id} @ ${ext.context.extension.version}`

  await ext.storage.set('lastOpenedAt', new Date().toISOString())
  ext.onTheme((theme) => document.documentElement.setAttribute('data-theme', theme))
  window.addEventListener('pagehide', () => ext.dispose())
}

void main()
