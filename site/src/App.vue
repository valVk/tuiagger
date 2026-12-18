<script setup>
import CopyCommand from './components/CopyCommand.vue'
import GuideOAuth from './components/GuideOAuth.vue'
import GuideScripts from './components/GuideScripts.vue'
import GuideVariables from './components/GuideVariables.vue'
import KeyReference from './components/KeyReference.vue'
import TerminalDemo from './components/TerminalDemo.vue'

const repo = 'https://github.com/valVK/tuiagger'

const steps = [
  {
    title: 'Install it',
    commands: ['brew install valVK/tuiagger/tuiagger'],
    note: 'With Go 1.26 or newer, on any system:',
    more: 'go install github.com/valVK/tuiagger/cmd/tuiagger@latest',
  },
  {
    title: 'Open a spec',
    commands: ['tuiagger https://petstore3.swagger.io/api/v3/openapi.json'],
    note: 'A URL or a file, JSON or YAML. OpenAPI 3.0 to 3.2 and Swagger 2.0.',
  },
  {
    title: 'Keep it as a project',
    commands: ['tuiagger import PetStore https://petstore3.swagger.io/api/v3/openapi.json', 'tuiagger PetStore'],
    note: 'Parameters, saved requests, environments and auth stay in ~/.tuiagger/PetStore.',
  },
  {
    title: 'Run the saved requests in CI',
    commands: ['tuiagger run PetStore --env staging --bail'],
    note: 'Runs every saved request with its tests, and exits with 1 when one fails.',
  },
]

const features = [
  { key: 't', title: 'Try it out', text: 'Parameters to fill in and a request body generated from the schema.' },
  { key: 'm', title: 'Request builder', text: 'Requests the spec doesn’t have, saved under your own tags.' },
  { key: 'P', title: 'Paste curl', text: 'A curl command from the clipboard becomes a request.' },
  { key: ',', title: 'Environments', text: 'Variables in URLs, headers and bodies, one set per environment.' },
  { key: 'A', title: 'Auth', text: 'Bearer, Basic, API keys, OAuth2 with PKCE and OpenID Connect.' },
  { key: '=', title: 'Captures and scripts', text: 'Keep a value from a response, or run JavaScript before and after.' },
  { key: 'H', title: 'History', text: 'The last 100 requests, ready to send again.' },
  { key: 'I', title: 'Several APIs', text: 'More specs in one project, each with its own auth and server.' },
  { key: 'S', title: 'Schemas', text: 'Every model of the spec, with a filter.' },
  { key: 'Y', title: 'Curl out', text: 'Each request as a curl command for sh, PowerShell or cmd.' },
]

const rules = [
  { keys: ['j', 'k', 'h', 'l'], text: 'Move, as in vim. Letters are commands until you start typing.' },
  { keys: ['i', 'a'], text: 'Edit the selected value, with the cursor at its start or end.' },
  { keys: ['Esc', 'Enter'], text: 'Stop typing and keep the text. In dialogs, Esc cancels.' },
]
</script>

<template>
  <div class="mx-auto max-w-[76rem] px-5 sm:px-8">
    <header class="flex items-center justify-between py-6">
      <a href="#top" class="text-[1.25rem] font-bold tracking-[-0.02em] text-ink [font-stretch:80%]">tuiagger</a>
      <nav aria-label="Sections" class="flex items-center gap-1 text-[0.9375rem] sm:gap-2">
        <a class="nav-link max-sm:hidden" href="#start">Get started</a>
        <a class="nav-link max-md:hidden" href="#variables">Variables</a>
        <a class="nav-link max-md:hidden" href="#scripts">Scripts</a>
        <a class="nav-link max-md:hidden" href="#oauth">OAuth</a>
        <a class="nav-link" href="#keys">Keys</a>
        <a class="nav-link" :href="repo">GitHub</a>
      </nav>
    </header>

    <main id="top">
      <section class="grid grid-cols-[minmax(0,1fr)] gap-8 pt-10 pb-14 sm:pt-16 lg:grid-cols-[1fr_29rem] lg:items-end lg:gap-14 lg:pb-16" aria-labelledby="title">
        <h1 id="title" class="headline m-0 text-ink">
          OpenAPI in your terminal<span class="cursor" aria-hidden="true"></span>
        </h1>
        <div class="lg:pb-2">
          <p class="m-0 max-w-[34rem] text-[1.1875rem] leading-[1.55] text-muted">
            Browse an OpenAPI or Swagger spec, send its requests and keep them, without leaving the terminal. Every action is one key.
          </p>
          <div class="mt-7">
            <CopyCommand command="brew install valVK/tuiagger/tuiagger" />
          </div>
        </div>
      </section>

      <TerminalDemo />

      <section id="start" class="scroll-mt-6 pt-28" aria-labelledby="start-title">
        <h2 id="start-title" class="section-title">Get started</h2>
        <ol class="m-0 mt-10 grid list-none gap-x-14 gap-y-12 p-0 md:grid-cols-2">
          <li v-for="(step, i) in steps" :key="step.title" class="grid grid-cols-[2.25rem_1fr] gap-x-3">
            <span class="pt-[0.1rem] font-mono text-[0.9375rem] font-semibold text-get" aria-hidden="true">{{ i + 1 }}</span>
            <div class="min-w-0">
              <h3 class="m-0 text-[1.25rem] font-semibold tracking-[-0.01em]">{{ step.title }}</h3>
              <div class="mt-3 grid gap-2">
                <CopyCommand v-for="command in step.commands" :key="command" :command="command" />
              </div>
              <p class="mt-3 mb-0 text-[0.9375rem] leading-relaxed text-muted">{{ step.note }}</p>
              <div v-if="step.more" class="mt-2">
                <CopyCommand :command="step.more" />
              </div>
            </div>
          </li>
        </ol>
      </section>

      <section class="pt-28" aria-labelledby="features-title">
        <h2 id="features-title" class="section-title">What it does</h2>
        <p class="mt-4 mb-0 max-w-[38rem] text-[1.0625rem] leading-relaxed text-muted">
          From reading a spec to running its requests in CI. Each part is a key away.
        </p>
        <ul class="m-0 mt-10 grid list-none gap-x-14 p-0 md:grid-cols-2">
          <li v-for="f in features" :key="f.title" class="grid grid-cols-[2.75rem_1fr] items-baseline border-t border-rule py-4">
            <span class="keycap justify-self-start">{{ f.key }}</span>
            <p class="m-0 text-[1rem] leading-snug">
              <span class="font-semibold text-ink">{{ f.title }}.</span>{{ ' ' }}<span class="text-muted">{{ f.text }}</span>
            </p>
          </li>
        </ul>
      </section>

      <section id="variables" class="scroll-mt-6 pt-28" aria-labelledby="variables-title">
        <h2 id="variables-title" class="section-title">Variables</h2>
        <p class="lead">
          Write <code class="ic">{{ '{' + '{name}' + '}' }}</code> anywhere in a request, and the value is filled in when it is sent.
          Keep a token, a host or an id once, and use it in every request.
        </p>
        <GuideVariables />
      </section>

      <section id="scripts" class="scroll-mt-6 pt-28" aria-labelledby="scripts-title">
        <h2 id="scripts-title" class="section-title">Scripts</h2>
        <p class="lead">
          JavaScript before a request is sent and after its response arrives: sign requests, test responses, pass values on.
          Scripts get a <code class="ic">pm</code> object for variables, the request, the response and tests.
        </p>
        <GuideScripts />
      </section>

      <section id="oauth" class="scroll-mt-6 pt-28" aria-labelledby="oauth-title">
        <h2 id="oauth-title" class="section-title">OAuth</h2>
        <p class="lead">
          For a spec with OAuth2 or OpenID Connect schemes, tuiagger gets the token itself, and sends it with every request that needs it.
        </p>
        <GuideOAuth />
      </section>

      <section id="keys" class="scroll-mt-6 pt-28" aria-labelledby="keys-title">
        <h2 id="keys-title" class="section-title">Keys</h2>
        <ul class="m-0 mt-8 grid list-none gap-3 p-0">
          <li v-for="rule in rules" :key="rule.text" class="grid grid-cols-[8.5rem_1fr] items-center gap-x-4 sm:grid-cols-[10rem_1fr]">
            <span class="flex flex-wrap gap-1">
              <span v-for="k in rule.keys" :key="k" class="keycap">{{ k }}</span>
            </span>
            <span class="text-[1.0625rem] text-ink">{{ rule.text }}</span>
          </li>
        </ul>
        <div class="mt-14">
          <KeyReference />
        </div>
      </section>
    </main>

    <footer class="mt-20 flex flex-wrap items-center justify-between gap-4 border-t border-rule py-8 text-[0.9375rem] text-muted">
      <p class="m-0">tuiagger is open source under the MIT license.</p>
      <p class="m-0 flex gap-5">
        <a class="hover:text-ink" :href="repo">Source</a>
        <a class="hover:text-ink" :href="`${repo}/releases`">Releases</a>
        <a class="hover:text-ink" :href="`${repo}/issues`">Issues</a>
      </p>
    </footer>
  </div>
</template>

<style scoped>
.headline {
  font-size: clamp(3rem, 8vw, 7.25rem);
  font-weight: 700;
  font-stretch: 78%;
  line-height: 0.94;
  letter-spacing: -0.012em;
  text-wrap: balance;
}

/* A terminal's block cursor: it blinks a few times when the page opens,
   then rests. */
.cursor {
  display: inline-block;
  width: 0.34em;
  height: 0.74em;
  margin-left: 0.1em;
  vertical-align: -0.04em;
  background: var(--color-get);
  animation: blink 1.1s steps(1, end) 0.6s 4;
}
@keyframes blink {
  50% {
    opacity: 0;
  }
}

.lead {
  margin: 1rem 0 0;
  max-width: 40rem;
  font-size: 1.0625rem;
  line-height: 1.6;
  color: var(--color-muted);
}

.section-title {
  margin: 0;
  font-size: clamp(2rem, 4.2vw, 3.25rem);
  font-weight: 700;
  font-stretch: 80%;
  line-height: 1;
  letter-spacing: -0.025em;
}

.nav-link {
  padding: 0.4rem 0.7rem;
  border-radius: 6px;
  color: var(--color-muted);
  transition:
    color 150ms ease-out,
    background-color 150ms ease-out;
}
.nav-link:hover {
  color: var(--color-ink);
  background: var(--color-mist);
}

@media (prefers-reduced-motion: reduce) {
  .cursor {
    animation: none;
  }
}
</style>
