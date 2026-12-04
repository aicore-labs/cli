import { connect } from '@aicore-labs/ui-sdk'

const status = document.querySelector<HTMLParagraphElement>('#status')
const settings = document.querySelector<HTMLPreElement>('#settings')
const stored = document.querySelector<HTMLParagraphElement>('#stored')
const save = document.querySelector<HTMLButtonElement>('#save')

async function main(): Promise<void> {
  const ext = await connect()
  if (status) status.textContent = `${ext.context.extension.id} @ ${ext.context.extension.version}`

  // permissions.storage must be "host" for these calls to be authorized.
  if (settings) settings.textContent = JSON.stringify(await ext.settings.get(), null, 2)

  const showStored = async (): Promise<void> => {
    const value = await ext.storage.get('lastSavedAt')
    if (stored) stored.textContent = value === null ? 'nothing stored yet' : `stored: ${value}`
  }

  save?.addEventListener('click', () => {
    void ext.storage.set('lastSavedAt', new Date().toISOString()).then(showStored)
  })
  await showStored()

  // Tools the Agent may call while this UI instance is open.
  ext.defineTool('page.summarise', async (args) => ({ summarised: true, received: args }))
  ext.onTheme((theme) => document.documentElement.setAttribute('data-theme', theme))
  window.addEventListener('pagehide', () => ext.dispose())
}

void main()
