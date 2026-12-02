<script setup lang="ts">
import { useRoute, useRouter } from 'vue-router';
import { t } from '../i18n';
import { sessionEndedRedirect } from './routing';
import { signIn, signOut } from '../session';
import './app.css';
const route = useRoute();
const router = useRouter();
async function retryLogout() {
  const target = sessionEndedRedirect(route, 'signedOut', true);
  try { await signOut(); } catch { if (target) await router.replace(target); }
}
function login() {
  const target = typeof route.query.return === 'string' ? route.query.return : '#/';
  signIn(target.startsWith('#/') ? target : '#/');
}
</script>
<template>
  <div class="preview-app">
    <a class="p-skip" href="#main" @click.prevent="($refs.main as HTMLElement)?.focus()">{{ t('preview.skip') }}</a>
    <header class="p-header"><span class="p-brand">SALESCOMPEL.</span></header>
    <main id="main" ref="main" class="p-main" tabindex="-1">
      <h1 tabindex="-1">{{ t('app.signedOut') }}</h1>
      <p v-if="route.query.reason === 'expired'" role="status">{{ t('app.sessionExpired') }}</p>
      <p v-else-if="route.query.reason === 'signInFailed'" role="status">{{ t('app.signInFailed') }}</p>
      <p v-else>{{ t('app.signInHint') }}</p>
      <p v-if="route.query.logoutError" role="alert">{{ t('app.logoutError') }}</p>
      <button v-if="route.query.logoutError" @click="retryLogout">{{ t('app.signOut') }}</button>
      <button class="p-primary" @click="login">{{ t('app.signIn') }}</button>
    </main>
  </div>
</template>
