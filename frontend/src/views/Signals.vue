<script setup lang="ts">
import { onMounted, ref } from 'vue'
import {
  jget,
  isUntrusted,
  triageSignal,
  confirmSignal,
  dismissSignal,
  freezeSignal,
  resumeSignal,
  resumeStaleSignals,
  type EntityRow,
  type SignalRow,
} from '../api'
import { usePolling } from '../polling'

const project = 'project-alpha'
const signals = ref<SignalRow[]>([])
const entities = ref<EntityRow[]>([])
const error = ref('')
const loaded = ref(false)
const busy = ref('')
const notice = ref('')

async function run(id: string, label: string, fn: () => Promise<unknown>): Promise<void> {
  busy.value = `${id}:${label}`
  notice.value = ''
  try {
    await fn()
    await load()
  } catch (e) {
    notice.value = e instanceof Error ? e.message : String(e)
  } finally {
    busy.value = ''
  }
}

function sourceOf(s: SignalRow): string {
  const ev = s.ext?.evidence?.[0]
  return ev?.source_a || ev?.source_b || 'sheet'
}

async function load(): Promise<void> {
  try {
    const [sigs, ents] = await Promise.all([
      jget<EntityRow[]>(`/api/signals?project=${project}`),
      jget<EntityRow[]>(`/api/entities?project=${project}`),
    ])
    signals.value = sigs as SignalRow[]
    entities.value = ents
    loaded.value = true
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

const polling = usePolling(load)
onMounted(() => { void load(); polling.start() })
</script>

<template>
  <div v-if="error" class="card error">加载失败：{{ error }}</div>
  <div class="card">
    <h2>信号清单（evidence 两来源值并陈 + 状态）</h2>
    <table>
      <thead><tr><th style="width:110px">类型</th><th>标题</th><th style="width:100px">状态</th><th style="width:40%">证据（结构化投影）</th><th style="width:200px">操作</th></tr></thead>
      <tbody>
        <tr v-for="s in signals" :key="s.id">
          <td><span class="kind">{{ s.ext?.kind ?? '' }}</span></td>
          <td>
            <RouterLink :to="`/entities/${s.id}?project=${project}`">{{ s.title }}</RouterLink>
            <span v-if="isUntrusted(s)" class="untrusted" title="不可信字段">⚠</span>
          </td>
          <td><span class="status" :class="s.status">{{ s.status }}</span></td>
          <td>
            <div v-for="(e, i) in s.ext?.evidence ?? []" :key="i" class="ev">
              <b>{{ e.field }}</b>：{{ e.source_a }}=<b>{{ e.value_a }}</b> vs {{ e.source_b }}=<b>{{ e.value_b }}</b>
            </div>
            <span v-if="!(s.ext?.evidence ?? []).length" class="ev">（无结构化证据）</span>
          </td>
          <td>
            <button v-if="s.status === 'new'" :disabled="!!busy" @click="run(s.id, 'triage', () => triageSignal(s.id))">认领</button>
            <template v-if="s.status === 'triaged'">
              <button :disabled="!!busy" @click="run(s.id, 'confirm', () => confirmSignal(s.id, 'risk'))">生成风险</button>
              <button :disabled="!!busy" @click="run(s.id, 'dismiss', () => dismissSignal(s.id, 'known', ''))">驳回(已知)</button>
            </template>
            <button v-if="s.status === 'stale_frozen'" :disabled="!!busy" @click="run(s.id, 'resume', () => resumeSignal(s.id))">恢复</button>
            <button v-if="s.status === 'new' || s.status === 'triaged'" :disabled="!!busy" @click="run(s.id, 'freeze', () => freezeSignal(s.id, sourceOf(s)))">冻结</button>
          </td>
        </tr>
        <tr v-if="loaded && !signals.length"><td colspan="5" class="empty">（无信号——运行 signald /api/scan 后刷新）</td></tr>
      </tbody>
    </table>
  </div>
  <div v-if="notice" class="card error">{{ notice }}</div>
  <div class="card">
    <button :disabled="!!busy" @click="run('batch', 'resume', () => resumeStaleSignals(project, ['sheet:stale']))">恢复 sheet 盲区冻结</button>
    <h2>实体清单（风险 / 需求 / 任务 · 按调用者裁剪）</h2>
    <table>
      <thead><tr><th>类型</th><th>标题</th><th>状态</th><th>责任人</th><th>来源</th></tr></thead>
      <tbody>
        <tr v-for="e in entities" :key="e.id">
          <td>{{ e.type }}</td>
          <td>
            <RouterLink :to="`/entities/${e.id}?project=${project}`">{{ e.title }}</RouterLink>
            <span v-if="isUntrusted(e)" class="untrusted" title="不可信字段">⚠</span>
          </td>
          <td>{{ e.status }}</td><td>{{ e.owner }}</td><td>{{ e.source_system }}</td>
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
.untrusted{color:#bf2600;font-size:12px;margin-left:4px}
button{margin-right:6px;padding:4px 8px;font-size:12px;cursor:pointer}
button:disabled{opacity:.5;cursor:not-allowed}
</style>
