<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { extension } from './extension'
import type { ExtensionClient } from './extension'

type Phase = 'connecting' | 'standalone' | 'ready' | 'failed'

const client = ref<ExtensionClient>()
const phase = ref<Phase>('connecting')
const theme = ref('dark')
const count = ref(0)
const notice = ref('')
let stopTheme: (() => void) | undefined

onMounted(async () => {
  // A bare `npm run dev` page has no embedding host to handshake with.
  if (window.parent === window) {
    phase.value = 'standalone'
    return
  }
  try {
    const ext = await extension()
    client.value = ext
    theme.value = ext.theme
    stopTheme = ext.onTheme((next) => {
      theme.value = next
    })
    count.value = Number((await ext.storage.get('count')) ?? 0)
    phase.value = 'ready'
  } catch (cause) {
    notice.value = cause instanceof Error ? cause.message : String(cause)
    phase.value = 'failed'
  }
})

onUnmounted(() => stopTheme?.())

function report(cause: unknown) {
  notice.value = cause instanceof Error ? cause.message : String(cause)
}

async function increment() {
  if (!client.value) return
  count.value += 1
  try {
    await client.value.storage.set('count', String(count.value))
  } catch (cause) {
    report(cause)
  }
}

async function notify() {
  try {
    await client.value?.notify({ title: 'Hello from your extension', body: `count is ${count.value}` })
  } catch (cause) {
    report(cause)
  }
}

async function popOut() {
  try {
    await client.value?.window.popout()
  } catch (cause) {
    report(cause)
  }
}

async function dock() {
  try {
    await client.value?.window.dock()
  } catch (cause) {
    report(cause)
  }
}
</script>

<template>
  <main class="app">
    <h1>Extension</h1>
    <p v-if="phase === 'connecting'">Connecting to the host…</p>
    <p v-else-if="phase === 'standalone'" class="app-note">
      This page only works inside Agent Studio. Add <code>ui.devUrl</code> to <code>manifest.json</code> and open the
      extension from the host.
    </p>
    <p v-else-if="phase === 'failed'" class="app-note">connect() failed: {{ notice }}</p>
    <template v-else>
      <dl>
        <dt>extension</dt>
        <dd>{{ client?.context.extension.id }}@{{ client?.context.extension.version }}</dd>
        <dt>host</dt>
        <dd>{{ client?.context.host.version }} ({{ client?.context.host.locale }})</dd>
        <dt>theme</dt>
        <dd>{{ theme }}</dd>
      </dl>
      <div class="app-actions">
        <button @click="increment">count is {{ count }}</button>
        <button @click="notify">notify</button>
        <button @click="popOut">pop out</button>
        <button @click="dock">dock</button>
      </div>
      <p v-if="notice" class="app-note">{{ notice }}</p>
    </template>
  </main>
</template>

<style scoped>
.app {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 1rem;
  padding: 2rem;
}

.app dl {
  display: grid;
  grid-template-columns: auto auto;
  gap: 0.25rem 1rem;
  margin: 0;
}

.app dt {
  color: var(--text-secondary, #888);
  text-align: right;
}

.app dd {
  margin: 0;
  text-align: left;
}

.app-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 0.5rem;
}

.app-note {
  color: var(--text-secondary, #888);
  font-size: 0.9rem;
  max-width: 40rem;
}
</style>
