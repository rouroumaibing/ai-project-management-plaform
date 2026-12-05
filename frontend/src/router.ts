import { createRouter, createWebHistory } from 'vue-router'
import Workbench from './views/Workbench.vue'
import Signals from './views/Signals.vue'
import Board from './views/Board.vue'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', component: Workbench },
    { path: '/signals', component: Signals },
    { path: '/board', component: Board },
  ],
})
