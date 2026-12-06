<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { jget, isUntrusted, type EntityRow, type MetricResp, type BlindspotsResp } from '../api'
import { usePolling } from '../polling'

const project = 'project-alpha'
const metric = ref<MetricResp | null>(null)
const blind = ref<string[]>([])
const signals = ref<EntityRow[]>([])
const risks = ref<EntityRow[]>([])
const error = ref('')
const loaded = ref(false)

function esc(s: unknown): string {
  const d = document.createElement('div')
  d.textContent = s == null ? '' : String(s)
  return d.innerHTML
}

async function load(): Promise<void> {
  try {
    const [m, b, sigs, ents] = await Promise.all([
      jget<MetricResp>(`/api/metric?name=risks_open_s0s1&project=${project}`),
      jget<BlindspotsResp>('/connect/blindspots'),
      jget<EntityRow[]>(`/api/signals?project=${project}`),
      jget<EntityRow[]>(`/api/entities?project=${project}&type=risk`),
    ])
    metric.value = m
    blind.value = b.blind_spots || []
    signals.value = sigs
    risks.value = [...ents].sort((a, b) =>
      (((a.ext?.severity as string) ?? 'S9)<') < ((b.ext?.severity as string) ?? 'S9)<') ? -1 : 1))
    loaded.value = true
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

// 只轮询列表页；详情/看板不刷新，避免覆盖用户正在看的证据回放。
const polling = usePolling(load)
onMounted(() => { void load(); polling.start() })
</script>

<template>
  <div v-if="blind.length" class="blindspots">
    ⚠ 数据源盲区：以下来源数据可能残缺，请谨慎解读 —— {{ blind.join('、') }}
  </div>
  <div v-if="error" class="blindspots">
    加载失败：{{ esc(error) }}（确认 dashboardd 网关已启动，见 docs/automation-context.md）
  </div>
  <div class="kpis">
    <div class="kpi"><h3>开放高风险（S0/S1）</h3><div class="num">{{ metric?.count ?? '–' }}</div><RouterLink to="/signals">查看 →</RouterLink></div>
    <div class="kpi"><h3>未处置信号</h3><div class="num">{{ signals.filter(s => s.status === 'new').length }}</div><RouterLink to="/signals">查看 →</RouterLink></div>
    <div class="kpi"><h3>数据源盲区</h3><div class="num">{{ blind.length }}</div></div>
  </div>
  <section>
    <h2>本迭代风险（S0/S1 优先）</h2>
    <table>
      <thead><tr><th>标题</th><th>严重度</th><th>状态</th><th>来源</th></tr></thead>
      <tbody>
        <tr v-for="r in risks.slice(0, 8)" :key="r.id">
          <td>
            <RouterLink :to="`/entities/${r.id}?project=${project}`">{{ r.title }}</RouterLink>
            <span v-if="isUntrusted(r)" class="untrusted" title="来源冲突/陈旧/受污染">⚠</span>
          </td>
          <td><span v-if="r.ext?.severity" class="sev" :class="r.ext.severity as string">{{ r.ext.severity }}</span></td>
          <td>{{ r.status }}</td>
          <td>{{ r.source_system }}</td>
        </tr>
        <tr v-if="loaded && !risks.length"><td colspan="4" class="empty">（无数据）</td></tr>
      </tbody>
    </table>
  </section>
  <section>
    <h2>最新信号（矛盾 / 陈旧 / 过程事实）</h2>
    <table>
      <thead><tr><th>类型</th><th>标题</th><th>状态</th></tr></thead>
      <tbody>
        <tr v-for="s in signals.slice(0, 8)" :key="s.id">
          <td><span class="kind">{{ s.ext?.kind ?? '' }}</span></td>
          <td>
            <RouterLink :to="`/entities/${s.id}?project=${project}`">{{ s.title }}</RouterLink>
            <span v-if="isUntrusted(s)" class="untrusted" title="来源冲突/陈旧/受污染">⚠</span>
          </td>
          <td>{{ s.status }}</td>
        </tr>
        <tr v-if="loaded && !signals.length"><td colspan="3" class="empty">（无信号）</td></tr>
      </tbody>
    </table>
  </section>
</template>

<style scoped>
.blindspots{background:var(--warn-bg);border:1px solid var(--warn-border);border-radius:6px;padding:10px 16px;margin-bottom:16px;color:#7a5d00}
.kpis{display:flex;gap:16px;margin-bottom:24px}
.kpi{background:#fff;border-radius:8px;padding:16px 20px;min-width:160px;box-shadow:0 1px 3px rgba(0,0,0,.08)}
.kpi h3{margin:0 0 8px;font-size:12px;color:var(--sub);font-weight:500}
.kpi .num{font-size:30px;font-weight:600}
.kpi a{font-size:12px;color:var(--blue);text-decoration:none}
section{background:#fff;border-radius:8px;padding:16px 20px;box-shadow:0 1px 3px rgba(0,0,0,.08);margin-bottom:16px}
section h2{margin:0 0 12px;font-size:14px;color:var(--ink)}
.sev{display:inline-block;padding:0 8px;border-radius:3px;font-size:12px;font-weight:600}
.sev.S0{background:#ff5630;color:#fff}.sev.S1{background:#ff8b00;color:#fff}
.sev.S2{background:#fffae6;color:#7a5d00}.sev.S3{background:#ebecf0;color:var(--sub)}
.untrusted{color:#bf2600;font-size:12px;margin-left:4px}
</style>
