<script setup>
import { computed } from 'vue'
import { highlight } from '../lib/highlight.js'

const props = defineProps({
  code: { type: String, required: true },
  title: { type: String, default: '' },
})

const tokens = computed(() => highlight(props.code.replace(/^\n|\n\s*$/g, '')))
</script>

<template>
  <figure class="code m-0 overflow-hidden rounded-xl bg-term">
    <figcaption v-if="title" class="border-b border-white/[0.06] px-4 py-2 font-mono text-[0.75rem] text-[#8a95a4]">{{ title }}</figcaption>
    <pre class="m-0 overflow-x-auto px-4 py-3.5 font-mono text-[0.8125rem] leading-[1.65] text-[var(--term-fg)]"><code><span
      v-for="(t, i) in tokens" :key="i" :class="t.kind && `tok-${t.kind}`">{{ t.text }}</span></code></pre>
  </figure>
</template>

<style scoped>
.code {
  box-shadow: 0 0 0 1px var(--terminal-edge);
}
.tok-comment {
  color: var(--ansi-bright-black);
}
.tok-string {
  color: var(--ansi-green);
}
.tok-variable {
  color: var(--ansi-yellow);
}
.tok-keyword {
  color: var(--ansi-magenta);
}
.tok-api {
  color: var(--ansi-cyan);
}
.tok-number {
  color: var(--ansi-yellow);
}
.tok-name {
  color: var(--ansi-cyan);
}
</style>
