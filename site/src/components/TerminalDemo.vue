<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import frames from '../data/frames.json'
import TerminalScreen from './TerminalScreen.vue'

const STEP_MS = 2800

const index = ref(0)
const playing = ref(false)
const focused = ref(false)
const pressed = ref(0)
const root = ref(null)

const frame = computed(() => frames[index.value])
const next = computed(() => frames[(index.value + 1) % frames.length])
const atEnd = computed(() => index.value === frames.length - 1)

let timer
let visible = false
const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)')

function schedule() {
  clearTimeout(timer)
  if (playing.value && visible && !document.hidden) {
    timer = setTimeout(() => go(index.value + 1), index.value === 0 ? STEP_MS + 800 : STEP_MS)
  }
}

function go(i) {
  index.value = (i + frames.length) % frames.length
  pressed.value++
}

function stop() {
  playing.value = false
}

function toggle() {
  playing.value = !playing.value
}

// keyName spells a key the way the demo's frames do.
function keyName(event) {
  if (event.key === 'Escape') return 'Esc'
  return event.key
}

function onKey(event) {
  if (event.metaKey || event.ctrlKey || event.altKey) return
  if (event.key === 'ArrowRight' || event.key === 'ArrowLeft') {
    stop()
    go(index.value + (event.key === 'ArrowRight' ? 1 : -1))
  } else if (!atEnd.value && keyName(event) === next.value.key) {
    stop()
    go(index.value + 1)
  } else if (atEnd.value && event.key === 'Enter') {
    stop()
    go(0)
  } else {
    return
  }
  event.preventDefault()
}

watch([playing, index], schedule)

let observer
function onVisibility() {
  schedule()
}

onMounted(() => {
  playing.value = !reducedMotion.matches
  observer = new IntersectionObserver(
    ([entry]) => {
      visible = entry.isIntersecting
      schedule()
    },
    { threshold: 0.35 },
  )
  observer.observe(root.value)
  document.addEventListener('visibilitychange', onVisibility)
})

onBeforeUnmount(() => {
  clearTimeout(timer)
  observer?.disconnect()
  document.removeEventListener('visibilitychange', onVisibility)
})
</script>

<template>
  <figure ref="root" class="m-0">
    <div
      class="terminal group relative overflow-hidden rounded-[14px] bg-term outline-none"
      tabindex="0"
      role="group"
      aria-roledescription="demo"
      :aria-label="`tuiagger demo, screen ${index + 1} of ${frames.length}: ${frame.caption}. Press the key shown below the screen, or the arrow keys, to move on.`"
      @keydown="onKey"
      @focus="focused = true"
      @blur="focused = false"
    >
      <div class="flex items-center gap-3 border-b border-white/[0.06] px-4 py-2.5 font-mono text-[0.75rem] text-[#8a95a4]">
        <span class="flex gap-1.5" aria-hidden="true">
          <span class="size-2.5 rounded-full bg-[#3a4552]"></span>
          <span class="size-2.5 rounded-full bg-[#3a4552]"></span>
          <span class="size-2.5 rounded-full bg-[#3a4552]"></span>
        </span>
        <span class="truncate"><span class="text-[#5c6878]">$</span> tuiagger https://petstore3.swagger.io/api/v3/openapi.json</span>
      </div>
      <div class="px-3 pt-2 pb-3 sm:px-5 sm:pt-3 sm:pb-4">
        <TerminalScreen :screen="frame.screen" />
      </div>
    </div>

    <figcaption class="mt-4 grid grid-cols-[minmax(0,1fr)] gap-4 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center">
      <div class="flex min-h-9 items-center gap-3">
        <Transition name="press" mode="out-in">
          <span :key="pressed" class="keycap keycap-dark min-w-[2.4em] text-[0.875rem]">{{ frame.key || '$' }}</span>
        </Transition>
        <p class="m-0 text-[1.0625rem] leading-snug text-ink" aria-live="polite">{{ frame.caption }}</p>
      </div>

      <div class="flex flex-wrap items-center gap-1">
        <button
          type="button"
          class="mr-2 inline-flex size-9 items-center justify-center rounded-full text-muted transition-colors duration-150 hover:bg-raised hover:text-ink active:scale-[0.96]"
          :aria-label="playing ? 'Pause the demo' : 'Play the demo'"
          @click="toggle"
        >
          <svg v-if="playing" viewBox="0 0 16 16" class="size-3.5" fill="currentColor" aria-hidden="true"><rect x="3" y="2" width="3.5" height="12" rx="1" /><rect x="9.5" y="2" width="3.5" height="12" rx="1" /></svg>
          <svg v-else viewBox="0 0 16 16" class="size-3.5" fill="currentColor" aria-hidden="true"><path d="M4 2.5v11a1 1 0 0 0 1.5.86l9-5.5a1 1 0 0 0 0-1.72l-9-5.5A1 1 0 0 0 4 2.5z" /></svg>
        </button>
        <button
          v-for="(f, i) in frames"
          :key="i"
          type="button"
          class="step"
          :class="{ 'step-on': i === index, 'step-seen': i < index }"
          :aria-label="`Screen ${i + 1}: ${f.caption}`"
          :aria-current="i === index ? 'step' : undefined"
          @click="stop(); go(i)"
        >
          <span class="font-mono">{{ f.key || '$' }}</span>
        </button>
      </div>
    </figcaption>

    <p class="mt-3 mb-0 text-[0.875rem] text-muted">
      <template v-if="!focused">Click the screen to drive it with the keys yourself.</template>
      <template v-else-if="atEnd">That is the tour. <span class="keycap">Enter</span> starts over.</template>
      <template v-else>Press <span class="keycap">{{ next.key }}</span> for the next screen, or use the arrow keys.</template>
    </p>
  </figure>
</template>

<style scoped>
.terminal {
  box-shadow:
    0 0 0 1px var(--terminal-edge),
    0 1px 0 rgb(255 255 255 / 0.04) inset,
    0 30px 60px -30px var(--terminal-shadow);
  transition: box-shadow 200ms ease-out;
}
.terminal:focus-visible {
  box-shadow:
    0 0 0 2px var(--color-fog),
    0 0 0 4px var(--color-get),
    0 30px 60px -30px var(--terminal-shadow);
}

.step {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 1.9rem;
  height: 1.9rem;
  padding: 0 0.35rem;
  font-size: 0.75rem;
  font-weight: 600;
  color: var(--color-muted);
  border-radius: 6px;
  transition:
    background-color 150ms ease-out,
    color 150ms ease-out;
}
.step:hover {
  color: var(--color-ink);
  background: var(--color-raised);
}
.step-seen {
  color: var(--color-ink);
}
.step-on {
  color: var(--color-on-get);
  background: var(--color-get);
}
.step-on:hover {
  color: var(--color-on-get);
  background: var(--color-get);
}

/* The keycap is pressed: it drops a pixel and comes back. */
.press-enter-active {
  transition:
    transform 180ms cubic-bezier(0.23, 1, 0.32, 1),
    opacity 180ms cubic-bezier(0.23, 1, 0.32, 1);
}
.press-leave-active {
  transition:
    transform 90ms ease-in,
    opacity 90ms ease-in;
}
.press-enter-from {
  transform: translateY(2px) scale(0.92);
  opacity: 0;
}
.press-leave-to {
  transform: translateY(2px);
  opacity: 0;
}

@media (prefers-reduced-motion: reduce) {
  .press-enter-active,
  .press-leave-active {
    transition: opacity 120ms linear;
  }
  .press-enter-from,
  .press-leave-to {
    transform: none;
  }
}
</style>
