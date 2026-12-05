<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { fetchRender } from '../api'
import { useRoute } from 'vue-router'

const route = useRoute()
const html = ref('')
const error = ref('')
const project = () => (typeof route.query.project === 'string' ? route.query.project : 'project-alpha')

async function load(): Promise<void> {
  error.value = ''
  try {
    html.value = await fetchRender(project())
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

onMounted(load)
watch(() => route.query.project, load)
</script>

<template>
  <!-- /render 是 M7 Spec 服务端渲染（平台核心能力，保留不动）；iframe 无法携带
       X-Caller-* 头，经 fetch + srcdoc 注入调用者身份做权限切片 -->
  <div v-if="error" class="render-error">看板加载失败：{{ error }}</div>
  <iframe v-else-if="html" class="board" :srcdoc="html" title="Spec 看板"></iframe>
  <div v-else class="render-error">看板加载中…</div>
</template>

<style scoped>
.board{width:100%;min-height:70vh;border:1px solid var(--line);border-radius:8px;background:#fff}
.render-error{background:#fff;border:1px solid var(--line);border-radius:8px;padding:16px;color:var(--sub)}
</style>
