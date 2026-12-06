import { createRouter, createWebHistory } from 'vue-router'
import Workbench from './views/Workbench.vue'
import Signals from './views/Signals.vue'
import Board from './views/Board.vue'
import AccessLog from './views/AccessLog.vue'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', component: Workbench },
    { path: '/signals', component: Signals },
    { path: '/board', component: Board },
    { path: '/access', component: AccessLog },
  ],
})
