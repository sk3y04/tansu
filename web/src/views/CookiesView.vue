<script setup lang="ts">
// CookiesView (M5): manage the Netscape cookie jar the extractors read. Values
// are write-only — the jar summary reports counts and names per domain, never a
// value, so a cookie set here is used by the next grab but never echoed back.
import { onMounted, ref } from "vue";
import { api } from "../api/client";
import PvButton from "../components/PvButton.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import PvState from "../components/PvState.vue";

interface CookieDomain {
  domain: string;
  count: number;
  names?: string[];
  soonestExpiry?: string;
}
interface CookieJar {
  total: number;
  domains: CookieDomain[];
}
interface CookieInput {
  domain: string;
  name: string;
  value: string;
  path?: string;
  expires?: string;
}

const jar = ref<CookieJar | null>(null);
const loading = ref(true);
const loadError = ref("");
const message = ref("");
const errorDetail = ref("");

const domain = ref("");
const name = ref("");
const value = ref("");
const path = ref("/");
const expires = ref("");
const adding = ref(false);

async function load() {
  loading.value = true;
  loadError.value = "";
  const { response, error } = await api.GET("/v1/cookies");
  loading.value = false;
  if (error || !response.ok) {
    loadError.value = `Could not load the cookie jar (${response.status}).`;
    return;
  }
  jar.value = (await response.json()) as CookieJar;
}

onMounted(load);

async function add() {
  message.value = "";
  errorDetail.value = "";
  if (!domain.value.trim() || !name.value.trim()) {
    errorDetail.value = "Domain and name are required.";
    return;
  }
  adding.value = true;
  const body: CookieInput = {
    domain: domain.value.trim(),
    name: name.value.trim(),
    value: value.value,
  };
  if (path.value.trim()) body.path = path.value.trim();
  if (expires.value.trim()) body.expires = expires.value.trim();
  const { response, error } = await api.POST("/v1/cookies", { body });
  adding.value = false;
  if (error || !response.ok) {
    const e = (error as { error?: { code?: string; message?: string } } | undefined)?.error;
    errorDetail.value = e ? `${e.code ?? "error"}: ${e.message ?? "cookie rejected"}` : `Add failed (${response.status}).`;
    return;
  }
  jar.value = (await response.json()) as CookieJar;
  message.value = `Stored ${name.value.trim()} for ${domain.value.trim()}. The value is not returned by GET.`;
  name.value = "";
  value.value = "";
}

async function removeDomain(d: string) {
  message.value = "";
  const { response } = await api.DELETE("/v1/cookies", {
    params: { query: { domain: d } },
  });
  if (response.ok) jar.value = (await response.json()) as CookieJar;
}

async function clearAll() {
  message.value = "";
  const { response } = await api.DELETE("/v1/cookies");
  if (response.ok) jar.value = (await response.json()) as CookieJar;
}
</script>

<template>
  <div class="cookies">
    <h2 class="cookies__title">
      Cookies
    </h2>

    <PvState
      v-if="loadError"
      state="error"
      :message="loadError"
      @retry="load"
    />
    <PvState
      v-else-if="loading"
      state="loading"
    />
    <template v-else>
      <PvPanel title="Jar">
        <template #actions>
          <span
            v-if="jar"
            class="cookies__total pv-numeric"
          >{{ jar.total }} cookie{{ jar.total === 1 ? "" : "s" }}</span>
          <PvButton
            size="sm"
            variant="ghost"
            :disabled="!jar || jar.total === 0"
            @click="clearAll"
          >
            Clear all
          </PvButton>
        </template>
        <PvEmpty
          v-if="!jar || jar.domains.length === 0"
          title="Jar is empty"
          hint="Add a cookie below; extractors that need it will pick it up on the next grab."
        />
        <ul
          v-else
          class="cookies__domains"
        >
          <li
            v-for="d in jar.domains"
            :key="d.domain"
            class="cookies__domain"
          >
            <div class="cookies__domain-head">
              <span class="pv-mono cookies__domain-name">{{ d.domain }}</span>
              <span class="pv-numeric cookies__domain-count">{{ d.count }}</span>
              <PvButton
                size="sm"
                variant="ghost"
                @click="removeDomain(d.domain)"
              >
                Remove
              </PvButton>
            </div>
            <p
              v-if="d.names && d.names.length"
              class="cookies__names pv-mono"
            >
              {{ d.names.join(", ") }}
            </p>
            <p
              v-if="d.soonestExpiry"
              class="cookies__expiry"
            >
              soonest expiry: {{ d.soonestExpiry }}
            </p>
          </li>
        </ul>
      </PvPanel>

      <PvPanel title="Add cookie">
        <div class="cookies__form">
          <label class="cookies__field">
            <span class="cookies__label">Domain</span>
            <input
              v-model="domain"
              class="cookies__input"
              type="text"
              placeholder=".youtube.com"
              autocomplete="off"
            >
          </label>
          <label class="cookies__field">
            <span class="cookies__label">Name</span>
            <input
              v-model="name"
              class="cookies__input"
              type="text"
              autocomplete="off"
            >
          </label>
          <label class="cookies__field cookies__field--wide">
            <span class="cookies__label">Value</span>
            <input
              v-model="value"
              class="cookies__input"
              type="text"
              placeholder="write-only — never returned"
              autocomplete="off"
            >
          </label>
          <label class="cookies__field">
            <span class="cookies__label">Path</span>
            <input
              v-model="path"
              class="cookies__input"
              type="text"
            >
          </label>
          <label class="cookies__field">
            <span class="cookies__label">Expires (RFC3339, optional)</span>
            <input
              v-model="expires"
              class="cookies__input"
              type="text"
              placeholder="session"
              autocomplete="off"
            >
          </label>
          <div class="cookies__submit">
            <PvButton
              variant="primary"
              :loading="adding"
              :disabled="!domain.trim() || !name.trim()"
              @click="add"
            >
              Add cookie
            </PvButton>
          </div>
          <p
            v-if="message"
            class="cookies__ok"
            role="status"
          >
            {{ message }}
          </p>
          <p
            v-if="errorDetail"
            class="cookies__err"
            role="alert"
          >
            {{ errorDetail }}
          </p>
        </div>
      </PvPanel>
    </template>
  </div>
</template>

<style scoped>
.cookies {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 64rem;
}
.cookies__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.cookies__total {
  font-size: 0.75rem;
  color: var(--pv-text-faint);
}
.cookies__domains {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-3);
}
.cookies__domain {
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-md);
  padding: var(--pv-space-3);
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-1);
}
.cookies__domain-head {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
}
.cookies__domain-name {
  font-weight: 600;
  font-size: 0.9375rem;
  flex: 1;
}
.cookies__domain-count {
  color: var(--pv-text-muted);
  font-size: 0.8125rem;
}
.cookies__names {
  margin: 0;
  font-size: 0.75rem;
  color: var(--pv-text-muted);
  word-break: break-all;
}
.cookies__expiry {
  margin: 0;
  font-size: 0.75rem;
  color: var(--pv-text-faint);
}
.cookies__form {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr));
  gap: var(--pv-space-3);
}
.cookies__field {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-1);
}
.cookies__field--wide {
  grid-column: 1 / -1;
}
.cookies__label {
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.cookies__input {
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-size: 0.875rem;
  padding: var(--pv-space-2) var(--pv-space-3);
}
.cookies__input:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.cookies__submit {
  grid-column: 1 / -1;
}
.cookies__ok {
  grid-column: 1 / -1;
  margin: 0;
  font-size: 0.875rem;
  color: var(--pv-success);
}
.cookies__err {
  grid-column: 1 / -1;
  margin: 0;
  font-size: 0.875rem;
  color: var(--pv-danger);
}
</style>