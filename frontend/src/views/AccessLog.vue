<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { accessLog, whoami, type PersonalAccess } from '../api'

const rows = ref<PersonalAccess[]>([])
const error = ref('')
const loaded = ref(false)

onMounted(async () => {
  try {
    const me = await whoami()
    rows.value = await accessLog(me.user)
    loaded.value = true
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
})
</script>

<template>
  <section>
    <h1>我的访问记录</h1>
    <p class="muted">谁在何时查看了我的个人任务明细（设计 C6 ⑤：被访问人可查）。</p>
    <p v-if="error" class="error">加载失败：{{ error }}</p>
    <table>
      <thead><tr><th>时间</th><th>访问者</th><th>角色</th><th>实体</th><th>用途</th></tr></thead>
      <tbody>
        <tr v-for="r in rows" :key="r.seq">
          <td>{{ r.created_at }}</td>
          <td>{{ r.actor }}</td>
          <td>{{ r.actor_role }}</td>
          <td>{{ r.entity_id }}</td>
          <td>{{ r.reason }}</td>
        </tr>
        <tr v-if="loaded && !rows.length"><td colspan="5" class="empty">（暂无访问记录）</td></tr>
      </tbody>
    </table>
  </section>
</template>
