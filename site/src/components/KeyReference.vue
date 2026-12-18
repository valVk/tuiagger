<script setup>
import { computed, ref } from 'vue'
import { sections } from '../lib/keybindings.js'

const all = sections()
const query = ref('')

function text(parts) {
  return parts.map((p) => p.key ?? p.text).join(' ')
}

// One character finds the key itself, case-sensitive: "A" is not "a".
// Anything longer searches keys, actions and places.
function matches(row, q) {
  if (q.length === 1) return row.keys.some((p) => p.key === q)
  const needle = q.toLowerCase()
  return [text(row.keys), text(row.action), row.where ?? ''].some((s) => s.toLowerCase().includes(needle))
}

const shown = computed(() => {
  const q = query.value.trim() || (query.value === ' ' ? 'Space' : '')
  if (!q) return all
  return all
    .map((section) => ({ ...section, rows: section.rows.filter((row) => matches(row, q)) }))
    .filter((section) => section.rows.length)
})

const count = computed(() => shown.value.reduce((n, s) => n + s.rows.length, 0))
</script>

<template>
  <div>
    <label class="block max-w-xl">
      <span class="mb-2 block text-[0.9375rem] font-semibold text-ink">Find a key</span>
      <input
        v-model="query"
        type="text"
        autocomplete="off"
        spellcheck="false"
        placeholder="Type a key, like x, or a word, like delete"
        class="w-full rounded-lg border border-rule bg-raised px-4 py-3 font-mono text-[0.9375rem] text-ink placeholder:font-sans placeholder:text-muted/70 focus:border-get focus:outline-none focus-visible:outline-none"
      />
    </label>
    <p class="mt-2 mb-0 text-[0.875rem] text-muted" aria-live="polite">
      <template v-if="query">{{ count }} {{ count === 1 ? 'key' : 'keys' }}</template>
      <template v-else>Keys are case-sensitive: <span class="keycap">A</span> is <span class="keycap">Shift</span>+<span class="keycap">a</span>.</template>
    </p>

    <div class="mt-10 gap-x-14 lg:columns-2">
      <section v-for="section in shown" :key="section.title" class="mb-10 break-inside-avoid">
        <h3 class="mb-3 border-b border-rule pb-2 text-[1.0625rem] font-semibold tracking-[-0.01em] text-ink">{{ section.title }}</h3>
        <dl class="m-0">
          <div
            v-for="(row, i) in section.rows"
            :key="i"
            class="grid grid-cols-[8.5rem_1fr] gap-x-4 py-[0.4rem] text-[0.9375rem] leading-snug sm:grid-cols-[10rem_1fr]"
          >
            <dt class="flex flex-wrap items-center gap-1 text-muted">
              <template v-for="(part, j) in row.keys" :key="j">
                <span v-if="part.key" class="keycap">{{ part.key }}</span>
                <span v-else class="text-[0.8125rem]">{{ part.text.trim() }}</span>
              </template>
            </dt>
            <dd class="m-0 text-ink/90">
              <span v-if="row.where" class="mr-1 text-muted">{{ row.where }}:</span>
              <template v-for="(part, j) in row.action" :key="j">
                <code v-if="part.key" class="rounded bg-mist px-1 font-mono text-[0.8125rem]">{{ part.key }}</code>
                <template v-else>{{ part.text }}</template>
              </template>
            </dd>
          </div>
        </dl>
      </section>
      <p v-if="!shown.length" class="m-0 text-muted">
        No key does that. Try a shorter word.
      </p>
    </div>
  </div>
</template>
