<script setup lang="ts">
import { RouterLink, RouterView } from 'vue-router'
import { login, logout, whoami, type Identity } from './api'
import { onMounted, ref } from 'vue'

const userId = ref('admin')
const password = ref('admin')
const identity = ref<Identity | null>(null)
const checking = ref(true)
const submitting = ref(false)
const loginError = ref('')

async function verify(): Promise<void> {
  checking.value = true
  try {
    identity.value = await whoami()
    loginError.value = ''
  } catch {
    identity.value = null
  } finally {
    checking.value = false
  }
}

async function submit(): Promise<void> {
  if (!userId.value.trim() || !password.value || submitting.value) return
  submitting.value = true
  loginError.value = ''
  try {
    identity.value = await login(userId.value, password.value)
    password.value = ''
  } catch (e) {
    loginError.value = e instanceof Error ? e.message : '登录失败，请重试'
  } finally {
    submitting.value = false
  }
}

async function signOut(): Promise<void> {
  await logout()
  identity.value = null
  userId.value = 'admin'
  password.value = 'admin'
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
        <RouterLink to="/actions" active-class="active">触达与审批</RouterLink>
        <RouterLink to="/board" active-class="active">看板</RouterLink>
        <RouterLink to="/access" active-class="active">我的访问记录</RouterLink>
        <RouterLink to="/settings" active-class="active">设置</RouterLink>
      </nav>
      <span class="who">
        {{ identity.user }}（{{ identity.role }}）
        <button class="link-btn" @click="signOut">退出</button>
      </span>
    </header>
    <main>
      <RouterView />
    </main>
  </template>

  <main v-else class="login-page">
    <section class="login-card">
      <div class="brand">AI PM</div>
      <h1>登录工作平台</h1>
      <p class="subtitle">使用你的平台账号查看项目态势、信号与审批。</p>

      <form @submit.prevent="submit">
        <label for="user-id">账号</label>
        <input
          id="user-id"
          v-model="userId"
          type="text"
          autocomplete="username"
          placeholder="admin"
          :disabled="submitting"
        />
        <label for="password">密码</label>
        <input
          id="password"
          v-model="password"
          type="password"
          autocomplete="current-password"
          placeholder="admin"
          :disabled="submitting"
        />
        <p v-if="loginError" class="error" role="alert">{{ loginError }}</p>
        <button class="submit" type="submit" :disabled="submitting || !userId.trim() || !password">
          {{ submitting ? '正在登录…' : '登录' }}
        </button>
      </form>

      <p v-if="checking" class="hint">正在检查登录状态…</p>
      <details class="demo">
        <summary>本地演示账号</summary>
        <p>默认账号 <code>admin</code> / 密码 <code>admin</code>（PM，可见 project-alpha）。</p>
        <p>其他演示账号：<code>u-exec</code>（管理层，任务层遮蔽）。生产环境由 IdP/secret 提供，不在前端展示。</p>
      </details>
    </section>
  </main>
</template>
