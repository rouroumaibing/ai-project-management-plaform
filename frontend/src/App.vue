<script setup lang="ts">
import { RouterLink, RouterView } from 'vue-router'
import { getToken, setToken, whoami, type Identity } from './api'
import { onMounted, ref } from 'vue'

const tokenInput = ref('')
const token = ref(getToken())
const identity = ref<Identity | null>(null)
const loginError = ref('')

async function verify(): Promise<void> {
  if (!token.value) return
  try {
    identity.value = await whoami()
    loginError.value = ''
  } catch {
    setToken('')
    token.value = ''
    identity.value = null
    loginError.value = '凭证无效或已过期，请重新登录'
  }
}

async function login(): Promise<void> {
  setToken(tokenInput.value)
  tokenInput.value = ''
  token.value = getToken()
  await verify()
}

function logout(): void {
  setToken('')
  token.value = ''
  identity.value = null
}

onMounted(verify)
</script>

<template>
  <template v-if="identity">
    <header>
      <span class="logo">AI PM 平台</span>
      <nav>
        <RouterLink to="/" exact-active-class="active">工作台</RouterLink>
        <RouterLink to="/signals" active-class="active">风险与信号</RouterLink>
        <RouterLink to="/board" active-class="active">看板</RouterLink>
        <RouterLink to="/access" active-class="active">我的访问记录</RouterLink>
      </nav>
      <span class="who">
        {{ identity.user }}（{{ identity.role }}）
        <button class="link-btn" @click="logout">退出</button>
      </span>
    </header>
    <main>
      <RouterView />
    </main>
  </template>
  <main v-else class="login">
    <section>
      <h1>登录 AI PM 平台</h1>
      <p>凭证由平台签发、归属个人（禁止共享 token）。本地开发可用 <code>fixtures/auth-users.json</code> 中的 dev token。</p>
      <form @submit.prevent="login">
        <input v-model="tokenInput" type="password" placeholder="Bearer token" autocomplete="off" />
        <button type="submit">登录</button>
      </form>
      <p v-if="loginError" class="error">{{ loginError }}</p>
    </section>
  </main>
</template>
