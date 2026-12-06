<script setup lang="ts">
import { onMounted, ref } from 'vue'
import {
  actionableRate, approve, dispatchApproved, effects, planReal, touchpoints,
  type ActionableRate, type Effect, type Touchpoint,
} from '../api'
import { usePolling } from '../polling'

const project = ref('project-alpha')
const source = ref('tracker')
const tps = ref<Touchpoint[]>([])
const effs = ref<Effect[]>([])
const rate = ref<ActionableRate | null>(null)
const error = ref('')
const notice = ref('')

async function load(): Promise<void> {
  try {
    const [t, e, r] = await Promise.all([
      touchpoints(project.value), effects(project.value), actionableRate(project.value),
    ])
    tps.value = t
    effs.value = e
    rate.value = r
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

async function act(fn: () => Promise<unknown>, ok: string): Promise<void> {
  error.value = ''
  notice.value = ''
  try {
    await fn()
    notice.value = ok
    await load()
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

function onApprove(eff: Effect, decision: 'approved' | 'rejected'): void {
  const answer = decision === 'rejected' ? window.prompt('拒绝原因：') || 'not approved' : 'reviewed in UI'
  void act(
    () => approve(eff.touchpoint_id, decision, answer, eff.correlation_id),
    `已记录：触达 ${eff.touchpoint_id} ${decision}`,
  )
}

const polling = usePolling(load)
onMounted(() => { void load(); polling.start() })
</script>

<template>
  <section>
    <h1>触达与审批</h1>
    <p class="muted">影子触达默认开启；真实发送需服务端显式执行门 + 审批，前端不能绕过。</p>
    <div class="bar">
      <label>项目 <input v-model="project" /></label>
      <label>来源
        <select v-model="source">
          <option value="tracker">tracker（内部）</option>
          <option value="mcp">mcp（受污染 / L3）</option>
        </select>
      </label>
      <button @click="act(() => planReal(project, source), '真实计划已生成（未发送）')">生成真实计划</button>
    </div>
    <p v-if="notice" class="notice">{{ notice }}</p>
    <p v-if="error" class="error">{{ error }}（执行门默认关闭时属预期行为）</p>
    <div v-if="rate" class="kpis">
      <div class="kpi">触达总数 <b>{{ rate.total }}</b></div>
      <div class="kpi">可行动 <b>{{ rate.actionable }}</b></div>
      <div class="kpi">未处置 <b>{{ rate.unhandled }}</b></div>
      <div class="kpi">可行动率 <b>{{ (rate.rate * 100).toFixed(0) }}%</b></div>
    </div>
    <div class="card">
      <h2>触达记录</h2>
      <table>
        <thead><tr><th>ID</th><th>级别</th><th>接收人</th><th>影子</th><th>投影（结构化）</th></tr></thead>
        <tbody>
          <tr v-for="t in tps" :key="t.id">
            <td>{{ t.id }}</td>
            <td><span :class="{ contaminated: t.contaminated }">{{ t.level }}</span></td>
            <td>{{ t.recipient }}</td>
            <td>{{ t.shadow ? '是' : '否' }}</td>
            <td>
              <span v-for="(kv, i) in t.projection" :key="i" class="kv">{{ kv.key }}={{ kv.value }} </span>
            </td>
          </tr>
          <tr v-if="!tps.length"><td colspan="5" class="empty">（暂无触达）</td></tr>
        </tbody>
      </table>
    </div>
    <div class="card">
      <h2>效果意图与审批</h2>
      <table>
        <thead><tr><th>效果</th><th>触达</th><th>状态</th><th>correlation</th><th>操作</th></tr></thead>
        <tbody>
          <tr v-for="e in effs" :key="e.id">
            <td>{{ e.id }}</td><td>{{ e.touchpoint_id }}</td><td>{{ e.status }}</td>
            <td class="corr">{{ e.correlation_id }}</td>
            <td>
              <button class="small" :disabled="e.status !== 'planned'" @click="onApprove(e, 'approved')">批准</button>
              <button class="small" :disabled="e.status !== 'planned'" @click="onApprove(e, 'rejected')">拒绝</button>
              <button class="small" @click="act(() => dispatchApproved(e.correlation_id), '已分发')">分发</button>
            </td>
          </tr>
          <tr v-if="!effs.length"><td colspan="5" class="empty">（暂无效果意图）</td></tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
.card{background:#fff;border-radius:8px;padding:16px 20px;box-shadow:0 1px 3px rgba(0,0,0,.08);margin-bottom:16px}
.card h2{margin:0 0 12px;font-size:14px}
.bar{display:flex;gap:12px;align-items:center;flex-wrap:wrap;margin-bottom:12px}
.kpis{display:flex;gap:16px;margin:12px 0}
.kpi{background:#fff;border-radius:8px;padding:10px 16px;font-size:13px;color:var(--sub)}
.kpi b{display:block;font-size:22px;color:var(--ink)}
.muted{color:var(--sub);font-size:13px}
.error{background:#ffebec;color:var(--danger);padding:10px 16px;border-radius:6px}
.notice{background:#e3fcef;color:#006644;padding:10px 16px;border-radius:6px}
.contaminated{color:var(--danger);font-weight:600}
.kv{font-size:12px;color:var(--sub)}
.corr{font-family:monospace;font-size:11px}
.small{padding:2px 8px;font-size:12px;margin-right:4px}
.empty{color:var(--sub)}
</style>
