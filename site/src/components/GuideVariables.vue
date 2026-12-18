<script setup>
import CodeBlock from './CodeBlock.vue'

const docs = 'https://github.com/valVK/tuiagger/blob/master/VARIABLES.md'

const body = `{
  "name": "{{fake.name}}",
  "email": "{{fake.email}}",
  "age": {{fake.number(18,90)}},
  "owner": "{{userId}}"
}`

const nested = `anotherPort=34
port={{anotherPort}}
url=http://localhost:{{port}}`

const once = `// One random value, used in several places as {{id}}
pm.variables.set('id', pm.variables.replaceIn('{{fake.uuid}}'));`

const fakes = [
  ['{{fake.name}}', 'Ada Moore'],
  ['{{fake.email}}', 'ada@example.com'],
  ['{{fake.uuid}}', '02e51106-6c1c-45eb-abcc-5420bcad7062'],
  ['{{fake.number(1,10)}}', '7'],
  ['{{fake.date(yyyy-MM-dd)}}', 'A date in that format'],
  ['{{fake.randomstring(new,paid,sent)}}', 'One of the arguments'],
  ['{{fake.regex("[A-Z]{3}-[0-9]{4}")}}', 'KWD-4821'],
  ['{{fake.address}}', 'A JSON object'],
]
</script>

<template>
  <div class="mt-10 grid gap-x-14 gap-y-12 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
    <div class="min-w-0">
      <h3 class="guide-h">Where values come from</h3>
      <table class="guide-table mt-4">
        <thead>
          <tr><th>Kind</th><th>Set with</th><th>Applies to</th></tr>
        </thead>
        <tbody>
          <tr><td class="font-semibold">Environment</td><td><span class="keycap">,</span>, then ENVIRONMENTS: <span class="keycap">o</span> adds one, <span class="keycap">Enter</span> activates it</td><td>Every collection, while active</td></tr>
          <tr><td class="font-semibold">Collection</td><td><span class="keycap">V</span> on the collection: one <code class="ic">name=value</code> per line</td><td>That collection</td></tr>
          <tr><td class="font-semibold">Captured</td><td><span class="keycap">=</span> on a value of a JSON response</td><td>Set again after every run</td></tr>
          <tr><td class="font-semibold">Script</td><td><code class="ic">pm.variables.set</code> or <code class="ic">pm.environment.set</code></td><td>That run, or the following requests too</td></tr>
        </tbody>
      </table>
      <p class="guide-p">When two have the same name, a script's wins, then the collection's, then the environment's.</p>

      <h3 class="guide-h mt-12">Which braces where</h3>
      <table class="guide-table mt-4">
        <tbody>
          <tr><td><code class="ic">{{ '{' + '{port}' + '}' }}</code></td><td>A variable. In parameters, headers, paths, bodies, credentials and other variables</td></tr>
          <tr><td><code class="ic">{port}</code></td><td>A variable of the spec's server URL. Set a variable <code class="ic">port</code> to change it; else the spec's default is used</td></tr>
          <tr><td><code class="ic">{petId}</code></td><td>A path parameter, filled in from PARAMETERS. Its value may be <code class="ic">{{ '{' + '{petId}' + '}' }}</code></td></tr>
          <tr><td><code class="ic">baseUrl</code></td><td>Supplies the host when the spec's server has none, like <code class="ic">/api/v3</code></td></tr>
        </tbody>
      </table>
    </div>

    <div class="grid min-w-0 content-start gap-6">
      <div>
        <CodeBlock title="Request body" :code="body" />
        <p class="guide-p">Values are text. Put quotes around strings yourself, and leave them off for numbers.</p>
      </div>
      <div>
        <CodeBlock title="Collection variables (V)" :code="nested" />
        <p class="guide-p">
          A value can use other variables, with braces; without them it is plain text. A collection's <code class="ic">url</code> may use the active environment's <code class="ic">port</code>.
        </p>
      </div>
    </div>
  </div>

  <div id="random" class="mt-20 scroll-mt-6 grid gap-x-14 gap-y-10 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
    <div class="min-w-0">
      <h3 class="guide-h">Random data</h3>
      <p class="guide-p">
        <code class="ic">{{ '{' + '{fake.function}' + '}' }}</code> is replaced with generated data from
        <a class="guide-link" href="https://github.com/brianvoe/gofakeit">gofakeit</a>, about 300 functions, with no setup.
        Arguments go in parentheses. It works wherever a variable does, including the values of variables.
      </p>
      <ul class="guide-list">
        <li>Each occurrence gets a new value, and so does each run.</li>
        <li>A wrong name or argument is an error, and the request isn't sent.</li>
        <li>Put quotes around a text argument with a comma in it.</li>
        <li>Request bodies are generated from the schema already; use <code class="ic">fake</code> where you want other values.</li>
      </ul>
      <div class="mt-6">
        <CodeBlock title="Pre-request script (<)" :code="once" />
      </div>
      <p class="guide-p">
        All functions and their arguments: <a class="guide-link" :href="docs + '#random-data'">VARIABLES.md</a>.
      </p>
    </div>

    <table class="guide-table min-w-0 self-start">
      <thead>
        <tr><th>Write</th><th>For example</th></tr>
      </thead>
      <tbody>
        <tr v-for="[write, example] in fakes" :key="write">
          <td><code class="font-mono text-[0.8125rem] text-ink">{{ write }}</code></td>
          <td class="text-muted">{{ example }}</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
