<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import {
  getEntity, getProvenance, isUntrusted,
  type EntityRow, type Evidence, type ProvenanceRow,
} from '../api'

const route = useRoute()
const id = computed(() => String(route.params.id ?? ''))
const project = computed(() => (typeof route.query.project === 'string' ? route.query.project : 'project-alpha'))
const entity = ref<EntityRow | null>(null)
const provenance = ref<ProvenanceRow[]>([])
const field = ref('status')
const error = ref('')
const loaded = ref(false)

const fields = computed(() => {
  const keys = ['status', ...Object.keys(entity.value?.ext ?? {})]
  return keys.filter((k, i) => keys.indexOf(k) === i)
})
const evidence = computed<Evidence[]>(() => {
  const raw = entity.value?.ext?.evidence
  return Array.isArray(raw) ? (raw as Evidence[]) : []
})

async function loadProvenance(): Promise<void> {
  provenance.value = await getProvenance(id.value, project.value, field.value)
}

async function load(): Promise<void> {
  error.value = ''
  try {
    entity.value = await getEntity(id.value, project.value)
    loaded.value = true
    if (entity.value) await loadProvenance()
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

onMounted(load)
watch([id, project], load)
watch(field, () => { void loadProvenance().catch((e) => { error.value = String(e) }) })
</script>

<template>
  <section>
    <h1>实体详情与证据回放</h1>
    <p class="muted">所有取数经语义层按当前身份裁剪；越权返回空结果，不暴露实体是否存在。</p>
    <p v-if="error" class="error">加载失败：{{ error }}</p>
    <p v-else-if="loaded && !entity" class="empty">（无可见实体）</p>
    <template v-if="entity">
      <div v-if="isUntrusted(entity)" class="untrusted">
        ⚠ 该记录含不可信字段（来源冲突 / 数据陈旧 / MCP 输入），不得当作已证实事实直接对外使用。
      </div>
      <div class="card">
        <h2>{{ entity.title }}</h2>
        <dl>
          <dt>类型</dt><dd>{{ entity.type }}</dd>
          <dt>状态</dt><dd>{{ entity.status }}</dd>
          <dt>可信度</dt><dd>{{ entity.trust }}</dd>
          <dt>新鲜度</dt><dd :class="{ stale: entity.freshness === 'stale' }">{{ entity.freshness || 'fresh' }}</dd>
          <dt>责任人</dt><dd>{{ entity.owner }}</dd>
          <dt>来源</dt><dd>{{ entity.source_system }} / {{ entity.source_ref }}</dd>
        </dl>
      </div>
      <div class="card">
        <h2>字段来源回放（原值并陈，不静默裁决）</h2>
        <label>字段：
          <select v-model="field">
            <option v-for="f in fields" :key="f" :value="f">{{ f }}</option>
          </select>
        </label>
        <table>
          <thead><tr><th>来源系统</th><th>来源引用</th><th>原值</th><th>时间</th></tr></thead>
          <tbody>
            <tr v-for="(p, i) in provenance" :key="i">
              <td>{{ p.source_system }}</td><td>{{ p.source_ref }}</td>
              <td>{{ String(p.value) }}</td><td>{{ p.as_of }}</td>
            </tr>
            <tr v-if="!provenance.length"><td colspan="4" class="empty">（该字段暂无来源原值记录）</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="evidence.length" class="card">
        <h2>矛盾信号证据（双来源原值）</h2>
        <table>
          <thead><tr><th>字段</th><th>来源 A</th><th>值 A</th><th>来源 B</th><th>值 B</th></tr></thead>
          <tbody>
            <tr v-for="(e, i) in evidence" :key="i">
              <td>{{ e.field }}</td><td>{{ e.source_a }}</td><td>{{ String(e.value_a) }}</td>
              <td>{{ e.source_b }}</td><td>{{ String(e.value_b) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </section>
</template>

<style scoped>
.card{background:#fff;border-radius:8px;padding:16px 20px;box-shadow:0 1px 3px rgba(0,0,0,.08);margin-bottom:16px}
.card h2{margin:0 0 12px;font-size:14px}
dl{display:grid;grid-template-columns:90px 1fr;gap:6px 12px;margin:0;font-size:13px}
dt{color:var(--sub)}dd{margin:0}
.untrusted{background:#fff4e5;border:1px solid #ffc266;border-radius:6px;padding:10px 16px;margin-bottom:16px;color:#7a4b00}
.stale{color:var(--danger)}
.muted{color:var(--sub);font-size:13px}
.error{background:#ffebec;color:var(--danger);padding:10px 16px;border-radius:6px}
.empty{color:var(--sub)}
</style>
