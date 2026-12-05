<script setup lang="ts">
import { RouterLink, RouterView } from 'vue-router'
import { setCaller, type CallerKey } from './api'
import { ref } from 'vue'

const caller = ref<CallerKey>('pm')
function onCaller(e: Event): void {
  caller.value = (e.target as HTMLSelectElement).value as CallerKey
  setCaller(caller.value)
}
</script>

<template>
  <header>
    <span class="logo">AI PM 平台</span>
    <nav>
      <RouterLink to="/" exact-active-class="active">工作台</RouterLink>
      <RouterLink to="/signals" active-class="active">风险与信号</RouterLink>
      <RouterLink to="/board" active-class="active">看板</RouterLink>
    </nav>
    <span class="who">身份（演示切换）:
      <select :value="caller" @change="onCaller">
        <option value="pm">PM（u-zhangsan）</option>
        <option value="dept">部门级领导</option>
        <option value="exec">公司级领导</option>
      </select>
    </span>
  </header>
  <main>
    <RouterView />
  </main>
</template>
