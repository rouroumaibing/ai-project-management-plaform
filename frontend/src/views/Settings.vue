<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { specs, whoami, type Identity, type SpecsResp } from '../api'

const identity = ref<Identity | null>(null)
const registry = ref<SpecsResp | null>(null)
const error = ref('')

onMounted(async () => {
  try {
    const [me, reg] = await Promise.all([whoami(), specs()])
    identity.value = me
    registry.value = reg
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
})
</script>

<template>
  <section>
    <h1>设置</h1>
    <p class="muted">凭证归属个人；默认 Spec 与安全执行门均由部署配置决定，不由前端切换。</p>
    <p v-if="error" class="error">加载失败：{{ error }}</p>
    <div class="card">
      <h2>当前身份（来自平台签发的 token）</h2>
      <dl>
        <dt>用户</dt><dd>{{ identity?.user || '–' }}</dd>
        <dt>角色</dt><dd>{{ identity?.role || '–' }}</dd>
        <dt>项目白名单</dt><dd>{{ identity?.projects?.join('、') || '（空 = 零可见）' }}</dd>
        <dt>用户组属性</dt><dd>{{ identity?.groups?.join('、') || '（无）' }}</dd>
      </dl>
    </div>
    <div class="card">
      <h2>Spec 注册与默认</h2>
      <dl>
        <dt>默认</dt><dd>{{ registry?.default || '–' }}</dd>
        <dt>已注册</dt><dd>{{ registry?.names?.join('、') || '–' }}</dd>
      </dl>
      <p class="muted">注册 ≠ 发布：切换默认需重启网关并显式指定 <code>-spec-name</code>。</p>
    </div>
    <div class="card">
      <h2>安全执行门（默认关闭）</h2>
      <ul>
        <li>真实触达：<code>AIPM_REAL_TOUCH=true</code> 且配置发送通道后才可能发送；L2/L3 另需人工审批。</li>
        <li>邮件 connector：<code>AIPM_MAIL_METADATA=true</code> 且仅项目共享域，默认只取 metadata。</li>
        <li>MCP：每个 agent 实例使用自己的 <code>.env</code> 凭证，工具集只读，无写工具。</li>
      </ul>
    </div>
  </section>
</template>

<style scoped>
.card{background:#fff;border-radius:8px;padding:16px 20px;box-shadow:0 1px 3px rgba(0,0,0,.08);margin-bottom:16px}
.card h2{margin:0 0 12px;font-size:14px}
dl{display:grid;grid-template-columns:110px 1fr;gap:6px 12px;margin:0;font-size:13px}
dt{color:var(--sub)}dd{margin:0}
.muted{color:var(--sub);font-size:13px}
.error{background:#ffebec;color:var(--danger);padding:10px 16px;border-radius:6px}
ul{margin:0;padding-left:20px;font-size:13px;line-height:1.7}
</style>
