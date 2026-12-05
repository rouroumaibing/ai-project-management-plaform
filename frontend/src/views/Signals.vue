<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { jget, type EntityRow, type SignalRow } from '../api'

const signals = ref<SignalRow[]>([])
const entities = ref<EntityRow[]>([])
const error = ref('')
const loaded = ref(false)

onMounted(async () => {
  try {
    const [sigs, ents] = await Promise.all([
      jget<EntityRow[]>('/api/signals?project=project-alpha'),
      jget<EntityRow[]>('/api/entities?project=project-alpha'),
    ])
    signals.value = sigs as SignalRow[]
    entities.value = ents
    loaded.value = true
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
})
</script>

<template>
  <div v-if="error" class="card error">加载失败：{{ error }}</div>
  <div class="card">
    <h2>信号清单（evidence 两来源值并陈 + 状态）</h2>
    <table>
      <thead><tr><th style="width:110px">类型</th><th>标题</th><th style="width:100px">状态</th><th style="width:40%">证据（结构化投影）</th></tr></thead>
      <tbody>
        <tr v-for="s in signals" :key="s.id">
          <td><span class="kind">{{ s.ext?.kind ?? '' }}</span></td>
          <td>{{ s.title }}</td>
          <td><span class="status" :class="s.status">{{ s.status }}</span></td>
          <td>
            <div v-for="(e, i) in s.ext?.evidence ?? []" :key="i" class="ev">
              <b>{{ e.field }}</b>：{{ e.source_a }}=<b>{{ e.value_a }}</b> vs {{ e.source_b }}=<b>{{ e.value_b }}</b>
            </div>
            <span v-if="!(s.ext?.evidence ?? []).length" class="ev">（无结构化证据）</span>
          </td>
        </tr>
        <tr v-if="loaded && !signals.length"><td colspan="4" class="empty">（无信号——运行 signald /api/scan 后刷新）</td></tr>
      </tbody>
    </table>
  </div>
  <div class="card">
    <h2>实体清单（风险 / 需求 / 任务 · 按调用者裁剪）</h2>
    <table>
      <thead><tr><th>类型</th><th>标题</th><th>状态</th><th>责任人</th><th>来源</th></tr></thead>
      <tbody>
        <tr v-for="e in entities" :key="e.id">
          <td>{{ e.type }}</td><td>{{ e.title }}</td><td>{{ e.status }}</td><td>{{ e.owner }}</td><td>{{ e.source_system }}</td>
        </tr>
        <tr v-if="loaded && !entities.length"><td colspan="5" class="empty">（无数据）</td></tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.card{background:#fff;border-radius:8px;padding:16px 20px;box-shadow:0 1px 3px rgba(0,0,0,.08);margin-bottom:16px}
.card h2{margin:0 0 12px;font-size:14px}
.error{background:#ffebec;color:var(--danger)}
</style>
