<script setup>
import CopyCommand from './CopyCommand.vue'

const flows = [
  {
    name: 'Client credentials',
    text: 'Client id and secret go straight to the token endpoint. For service-to-service APIs.',
  },
  {
    name: 'Password',
    text: 'Also a username and password. The password is used once and not saved.',
  },
  {
    name: 'Authorization code',
    text: 'Your browser opens the provider’s login page; tuiagger waits for the redirect, with PKCE. You have 3 minutes to sign in.',
  },
  {
    name: 'OpenID Connect',
    text: 'The endpoints come from the spec’s discovery URL. Authorization code with the scope openid, or client credentials.',
  },
  {
    name: 'Implicit',
    text: 'Its token only reaches a browser page. Get one elsewhere and paste it as the scheme’s credential in AUTH.',
  },
]
</script>

<template>
  <div class="mt-10 grid gap-x-14 gap-y-12 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
    <div class="min-w-0">
      <h3 class="guide-h">Get a token</h3>
      <ol class="guide-steps">
        <li>Press <span class="keycap">,</span> to open the info panel, and <span class="keycap">Tab</span> to AUTH.</li>
        <li>Move to the OAuth2 or OpenID Connect scheme with <span class="keycap">j</span> / <span class="keycap">k</span>.</li>
        <li>
          Press <span class="keycap">t</span>. Fill in client id, client secret and scopes; <span class="keycap">Tab</span> moves between fields,
          and <span class="keycap">Ctrl+n</span> switches the flow if the spec has several.
        </li>
        <li>
          <span class="keycap">Enter</span> requests the token. It is stored for that scheme, and every request that needs the
          scheme sends it as <code class="ic">Authorization: Bearer …</code>
        </li>
      </ol>
      <ul class="guide-list mt-6">
        <li>
          Fields take variables: <code class="ic">{{ '{' + '{clientSecret}' + '}' }}</code> keeps the secret in an environment.
        </li>
        <li>Tokens aren’t refreshed. When one expires, press <span class="keycap">t</span> again; the form remembers everything but the password.</li>
        <li>
          A saved request or a collection can use the token too: <span class="keycap">A</span>, then the type
          <code class="ic">scheme: name</code>.
        </li>
        <li><span class="keycap">x</span> on the scheme clears the stored token.</li>
      </ul>
    </div>

    <div class="min-w-0">
      <h3 class="guide-h">Flows</h3>
      <dl class="m-0 mt-4">
        <div v-for="flow in flows" :key="flow.name" class="border-b border-rule py-3.5 first:border-t">
          <dt class="font-semibold text-ink">{{ flow.name }}</dt>
          <dd class="m-0 mt-1 text-[0.9375rem] leading-relaxed text-muted">{{ flow.text }}</dd>
        </div>
      </dl>
      <h3 class="guide-h mt-10">Redirect URL</h3>
      <p class="guide-p">For the authorization code flow, register this redirect URL with your provider. The port is fixed, as most providers accept only URLs registered in advance.</p>
      <div class="mt-3">
        <CopyCommand command="http://127.0.0.1:8765/callback" :prompt="false" />
      </div>
    </div>
  </div>
</template>
