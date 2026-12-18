<script setup>
import CodeBlock from './CodeBlock.vue'

const order = ['Pre-request script', 'Variables filled in', 'Request sent', 'Captures', 'Post-response script']

const pre = `// Runs before the request; what it changes is sent.
const ts = Date.now().toString();
pm.request.headers.upsert({ key: 'X-Timestamp', value: ts });

// For this run only, usable as {{requestId}}
pm.variables.set('requestId', 'req-' + ts);`

const post = `pm.test('status is 200', () => pm.response.to.have.status(200));

const pets = pm.response.json();
pm.test('returns pets', () => {
  pm.expect(pets).to.be.an('array').that.is.not.empty;
});

// Kept for the following requests, as {{petId}}
pm.environment.set('petId', pets[0].id);
console.log('first pet:', pets[0].name);`

const api = [
  ['pm.environment', 'get, set, unset, has, replaceIn, toObject. set keeps the value for the following requests'],
  ['pm.variables', 'The same, for this run only'],
  ['pm.request', 'method, url, headers (get, upsert, add, remove), body (raw, update). Changes in the pre-request script are sent'],
  ['pm.response', 'code, status, responseTime, headers, text(), json()'],
  ['pm.response.to', 'have.status(200), have.header(name), have.jsonBody(), be.ok, be.notFound, not…'],
  ['pm.test(name, fn)', 'A named test: passes if fn doesn’t throw'],
  ['pm.expect(value)', 'Chai-style: equal, eql, include, above, below, within, match, oneOf, lengthOf, keys, property, a / an, ok, empty, not'],
  ['console.log', 'Prints under CONSOLE'],
  ['pm.info', 'requestName, and eventName: prerequest or test'],
]
</script>

<template>
  <ol class="m-0 mt-10 flex list-none flex-wrap items-center gap-y-3 p-0 text-[0.9375rem]" aria-label="What happens when a request runs, in order">
    <li v-for="(stage, i) in order" :key="stage" class="flex items-center">
      <span
        class="rounded-full border px-3.5 py-1.5"
        :class="i === 0 || i === order.length - 1 ? 'border-get bg-raised font-semibold text-ink' : 'border-rule text-muted'"
      >{{ stage }}</span>
      <svg v-if="i < order.length - 1" class="mx-1.5 size-4 text-rule" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <path d="M3 8h10m-4-4 4 4-4 4" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
    </li>
  </ol>

  <div class="mt-12 grid gap-x-14 gap-y-12 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
    <div class="min-w-0">
      <h3 class="guide-h">Write one</h3>
      <ol class="guide-steps">
        <li>Select an endpoint or a saved request.</li>
        <li>
          Press <span class="keycap">&lt;</span> for the pre-request script or <span class="keycap">&gt;</span> for the post-response one.
          It opens in <code class="ic">$EDITOR</code>.
        </li>
        <li>Save and close the editor. The script belongs to that endpoint or request.</li>
        <li>
          Execute with <span class="keycap">e</span>. Results appear under TESTS and CONSOLE in the response.
        </li>
      </ol>
      <ul class="guide-list mt-6">
        <li>A pre-request script that fails stops the request.</li>
        <li>Scripts have 2 seconds, and no access to files or the network.</li>
        <li><code class="ic">tuiagger run</code> runs them too, and exits with 1 when a test fails.</li>
      </ul>
    </div>
    <div class="grid min-w-0 content-start gap-6">
      <CodeBlock title="Pre-request script (<)" :code="pre" />
      <CodeBlock title="Post-response script (>)" :code="post" />
    </div>
  </div>

  <h3 class="guide-h mt-14">What a script can use</h3>
  <table class="guide-table mt-4">
    <tbody>
      <tr v-for="[name, text] in api" :key="name">
        <td class="w-[13rem] whitespace-nowrap"><code class="font-mono text-[0.8125rem] text-ink">{{ name }}</code></td>
        <td class="text-muted">{{ text }}</td>
      </tr>
    </tbody>
  </table>
  <p class="guide-p">Also <code class="ic">btoa</code> and <code class="ic">atob</code>, for Basic credentials and similar.</p>
</template>
