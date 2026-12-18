<script setup>
import { computed } from 'vue'
import { parseScreen } from '../lib/ansi.js'

const props = defineProps({
  screen: { type: String, required: true },
  columns: { type: Number, default: 110 },
})

const lines = computed(() => parseScreen(props.screen))
</script>

<template>
  <div class="screen" :style="{ '--columns': columns }">
    <pre aria-hidden="true"><template v-for="(line, i) in lines" :key="i"><span
      v-for="(run, j) in line" :key="j" :style="run.style">{{ run.text }}</span>{{ '\n' }}</template></pre>
  </div>
</template>

<style scoped>
.screen {
  container-type: inline-size;
}
pre {
  margin: 0;
  font-family: var(--font-mono);
  /* JetBrains Mono is 0.6em wide: the screen fills the box at any width. */
  font-size: calc(100cqi / (var(--columns) * 0.6));
  line-height: 1.2;
  color: var(--term-fg);
  font-variant-ligatures: none;
  white-space: pre;
  overflow: hidden;
}
</style>
