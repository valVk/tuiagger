<script setup>
import { ref } from 'vue'

const props = defineProps({
  command: { type: String, required: true },
  prompt: { type: Boolean, default: true },
})

const copied = ref(false)
let timer

async function copy() {
  try {
    await navigator.clipboard.writeText(props.command)
    copied.value = true
    clearTimeout(timer)
    timer = setTimeout(() => (copied.value = false), 1600)
  } catch {
    copied.value = false
  }
}
</script>

<template>
  <div class="flex items-stretch overflow-hidden rounded-lg border border-rule bg-mist font-mono text-[0.875rem]">
    <code class="flex-1 overflow-x-auto px-4 py-3 whitespace-pre text-ink"><span v-if="prompt" class="select-none text-muted">$ </span>{{ command }}</code>
    <button
      type="button"
      class="shrink-0 border-l border-rule px-4 text-[0.8125rem] font-sans font-semibold text-muted transition-colors duration-150 hover:bg-raised hover:text-ink active:scale-[0.97]"
      :aria-label="copied ? 'Copied' : `Copy: ${command}`"
      @click="copy"
    >
      <span class="inline-block w-[3.5em]" aria-live="polite">{{ copied ? 'Copied' : 'Copy' }}</span>
    </button>
  </div>
</template>
