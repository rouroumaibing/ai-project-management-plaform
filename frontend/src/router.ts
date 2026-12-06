import { createRouter, createWebHistory } from 'vue-router'
import Workbench from './views/Workbench.vue'
import Signals from './views/Signals.vue'
import Board from './views/Board.vue'
import AccessLog from './views/AccessLog.vue'
import EntityDetail from './views/EntityDetail.vue'
import Actions from './views/Actions.vue'
import Settings from './views/Settings.vue'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', component: Workbench },
    { path: '/signals', component: Signals },
    { path: '/entities/:id', component: EntityDetail, props: true },
    { path: '/actions', component: Actions },
    { path: '/board', component: Board },
    { path: '/access', component: AccessLog },
    { path: '/settings', component: Settings },
  ],
})
