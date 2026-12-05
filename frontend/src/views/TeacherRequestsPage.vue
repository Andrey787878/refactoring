<script setup>
import { ref, computed, onMounted } from 'vue'
import AppHeader from '../components/AppHeader.vue'
import AppSidebar from '../components/AppSidebar.vue'
import { disciplinesApi } from '../api/disciplines'
import { directoryApi } from '../api/directory'
import { retakeRequestsApi } from '../api/retakeRequests'
import { debtsApi } from '../api/debts'
import { fmtDate as fmtDateTZ, fmtTime } from '../utils/datetime'
import RetakeCreationForm from '../components/RetakeCreationForm.vue'

const sidebarOpen = ref(false)

// ── Tabs ──────────────────────────────────────────────────
const activeTab = ref('my-requests')

// ── Shared constants ──────────────────────────────────────
const STATUS_LABELS = { pending: 'Ожидает', approved: 'Одобрена', rejected: 'Отклонена' }
const TYPE_LABELS   = { normal: 'Обычная', regular: 'Обычная', commission: 'С комиссией' }

// ── My Requests data ──────────────────────────────────────
const disciplines   = ref([])
const myRequests    = ref([])
const myLoading     = ref(true)
const discMapMy     = ref({})

async function loadMyRequests() {
  myLoading.value = true
  try {
    const [reqRes, discsRes] = await Promise.allSettled([
      retakeRequestsApi.listMy({ limit: 200 }),
      disciplinesApi.getAll({ limit: 500 }),
    ])
    if (discsRes.status === 'fulfilled')
      (discsRes.value.data.items ?? []).forEach(d => { discMapMy.value[d.id] = d.name || d.code })
    if (reqRes.status === 'fulfilled')
      myRequests.value = reqRes.value.data.items ?? reqRes.value.data ?? []
  } finally {
    myLoading.value = false
  }
}

onMounted(async () => {
  await Promise.allSettled([
    loadMyRequests(),
    disciplinesApi.myAsTeacher().then(r => { disciplines.value = r.data.items ?? r.data ?? [] }).catch(() => {}),
  ])
})

function fmtDate(iso) {
  if (!iso) return '—'
  return fmtDateTZ(iso, { day: '2-digit', month: '2-digit', year: 'numeric' })
}

const statusFilter = ref('all')
const filteredRequests = computed(() =>
  statusFilter.value === 'all'
    ? myRequests.value
    : myRequests.value.filter(r => r.status === statusFilter.value)
)
const pendingCount = computed(() => myRequests.value.filter(r => r.status === 'pending').length)

// Edit-модалка удалена сознательно. По ТЗ редактировать заявку на
// СОЗДАНИЕ пересдачи нельзя — изменения УЖЕ НАЗНАЧЕННОЙ пересдачи
// идут через отдельный flow «заявка на изменение» (см.
// /api/retake-change-requests, кнопка «Запросить изменения» на
// /retakes). Pending-заявка живёт максимум до решения декана; если
// препод передумал — он может подать новую вместо неё.

// ── Detail modal ──────────────────────────────────────────
const detailModal = ref(null)
const studentsExpanded = ref(false)

async function openDetail(r) {
  const p = r.payload || {}
  const d = p.scheduled_at ? new Date(p.scheduled_at) : null
  const pad = (n) => String(n).padStart(2, '0')
  detailModal.value = {
    subject:      discMapMy.value[p.discipline_id] || 'Дисциплина',
    status:       r.status,
    submittedAt:  r.created_at
      ? new Date(r.created_at).toLocaleDateString('ru-RU', { day: '2-digit', month: 'long', year: 'numeric' })
      : '—',
    type:         p.kind || 'regular',
    date:         d ? d.toLocaleDateString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric' }) : '—',
    time:         d ? `${pad(d.getHours())}:${pad(d.getMinutes())}` : '—',
    duration:     p.duration_minutes ?? '—',
    building:     p.building || '',
    room:         p.room || '',
    group:        '',
    teachers:     [],
    students:     [],
    loadingParts: true,
    description:  p.notes || '',
    rejectReason: r.decision_reason || '',
    _raw:         r,
  }

  try {
    // Загружаем преподавателей и должников по дисциплине параллельно
    const [teachersRes, debtorsRes, ...debtResults] = await Promise.allSettled([
      directoryApi.listTeachers(),
      directoryApi.listDebtors(p.discipline_id),
      ...(p.student_debt_ids || []).map(dId => debtsApi.getById(dId)),
    ])

    if (!detailModal.value) return

    // Преподаватели: карта id → ФИО
    if (teachersRes.status === 'fulfilled') {
      const tList = teachersRes.value.data.items ?? teachersRes.value.data ?? []
      const tMap = {}
      tList.forEach(t => {
        tMap[t.id] = [t.last_name, t.first_name, t.middle_name].filter(Boolean).join(' ')
      })
      detailModal.value.teachers = (p.teacher_ids || [])
        .map(id => tMap[id])
        .filter(Boolean)
    }

    // Студенты: из listDebtors получаем ФИО по student_id
    // debtResults содержат {student_id} — резолвим через карту должников
    const studentMap = {}
    if (debtorsRes.status === 'fulfilled') {
      const dList = debtorsRes.value.data.items ?? debtorsRes.value.data ?? []
      dList.forEach(d => {
        studentMap[d.student_id] = [d.last_name, d.first_name, d.middle_name].filter(Boolean).join(' ')
      })
    }
    detailModal.value.students = debtResults
      .filter(r => r.status === 'fulfilled')
      .map(r => {
        const debt = r.value.data ?? r.value
        return studentMap[debt.student_id] || null
      })
      .filter(Boolean)
  } catch { /* не критично */ } finally {
    if (detailModal.value) detailModal.value.loadingParts = false
  }
}

function closeDetail() { detailModal.value = null; studentsExpanded.value = false }
</script>

<template>
  <div class="teacher-req-root">

    <AppSidebar :open="sidebarOpen" @close="sidebarOpen = false" />

    <div class="page-wrap">
      <AppHeader @open-sidebar="sidebarOpen = true" />

      <main class="main">
        <div class="content-wrap">

          <!-- ── Tab switcher ── -->
          <div class="page-tabs">
            <button class="tab-btn" :class="{ active: activeTab === 'my-requests' }" @click="activeTab = 'my-requests'">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M22 12h-6l-2 3H10l-2-3H2"/><path d="M5.45 5.11L2 12v6a2 2 0 002 2h16a2 2 0 002-2v-6l-3.45-6.89A2 2 0 0016.76 4H7.24a2 2 0 00-1.79 1.11z"/>
              </svg>
              Мои заявки
              <span v-if="pendingCount > 0" class="tab-badge">{{ pendingCount }}</span>
            </button>
            <button class="tab-btn" :class="{ active: activeTab === 'submit' }" @click="activeTab = 'submit'">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
                <circle cx="12" cy="12" r="10"/><line x1="12" y1="8" x2="12" y2="16"/><line x1="8" y1="12" x2="16" y2="12"/>
              </svg>
              Подать заявку
            </button>
          </div>

          <!-- ── My Requests tab ── -->
          <div v-if="activeTab === 'my-requests'" class="section-card">
            <div class="table-header">
              <h2 class="section-title" style="margin:0">Мои заявки</h2>
              <div class="table-header-actions">
                <select class="filter-select" v-model="statusFilter">
                  <option value="all">Все статусы</option>
                  <option value="pending">Ожидает</option>
                  <option value="approved">Одобрена</option>
                  <option value="rejected">Отклонена</option>
                </select>
                <button class="btn-primary btn-sm-primary" @click="activeTab = 'submit'">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round">
                    <line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/>
                  </svg>
                  Подать заявку
                </button>
              </div>
            </div>

            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr class="head-row">
                    <th>№</th>
                    <th>Дисциплина</th>
                    <th>Тип</th>
                    <th>Дата</th>
                    <th>Время</th>
                    <th>Статус</th>
                    <th>Подана</th>
                    <th>Действия</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(r, i) in filteredRequests" :key="r.id">
                    <td class="td-num">{{ i + 1 }}</td>
                    <td class="td-subject">{{ discMapMy[r.payload?.discipline_id] || '—' }}</td>
                    <td>{{ TYPE_LABELS[r.payload?.kind] || r.payload?.kind }}</td>
                    <td class="td-nowrap">{{ fmtDate(r.payload?.scheduled_at) }}</td>
                    <td>{{ fmtTime(r.payload?.scheduled_at) || '—' }}</td>
                    <td>
                      <span class="status-badge" :class="'status-' + r.status">
                        {{ STATUS_LABELS[r.status] }}
                      </span>
                    </td>
                    <td class="td-nowrap td-soft">{{ fmtDate(r.created_at) }}</td>
                    <td>
                      <div class="action-btns">
                        <button class="btn-sm btn-outline" @click="openDetail(r)">Подробнее</button>
                      </div>
                    </td>
                  </tr>
                  <tr v-if="filteredRequests.length === 0">
                    <td colspan="8" class="empty-row">
                      <div class="empty-cell">
                        <span>Заявок пока нет</span>
                        <button class="btn-link" @click="activeTab = 'submit'">Подать первую заявку →</button>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>

          <RetakeCreationForm
            :visible="activeTab === 'submit'"
            :disciplines="disciplines"
            :refresh-requests="loadMyRequests"
            @submitted="activeTab = 'my-requests'"
          />

        </div>
      </main>
    </div>

    <!-- ── Detail modal ── -->
    <Teleport to="body">
      <Transition name="modal">
        <div v-if="detailModal" class="modal-overlay" @click.self="closeDetail">
          <div class="modal modal--detail">

            <div class="modal-head">
              <span class="modal-title">{{ detailModal.subject }}</span>
              <button class="modal-close" @click="closeDetail" aria-label="Закрыть">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round"><path d="M18 6L6 18M6 6l12 12"/></svg>
              </button>
            </div>

            <div class="modal-body">

              <!-- Status hero -->
              <div class="detail-hero" :class="'hero-' + detailModal.status">
                <div class="detail-hero-icon">
                  <svg v-if="detailModal.status === 'pending'"  viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/></svg>
                  <svg v-if="detailModal.status === 'approved'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M22 11.08V12a10 10 0 11-5.93-9.14"/><polyline points="22 4 12 14.01 9 11.01"/></svg>
                  <svg v-if="detailModal.status === 'rejected'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="10"/><line x1="15" y1="9" x2="9" y2="15"/><line x1="9" y1="9" x2="15" y2="15"/></svg>
                </div>
                <div>
                  <div class="detail-hero-status">{{ STATUS_LABELS[detailModal.status] }}</div>
                  <div class="detail-hero-date">Подана {{ detailModal.submittedAt }}</div>
                </div>
              </div>

              <!-- Reject reason -->
              <div v-if="detailModal.status === 'rejected' && detailModal.rejectReason" class="reject-banner">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="10"/><line x1="12" y1="8" x2="12" y2="12"/><line x1="12" y1="16" x2="12.01" y2="16"/></svg>
                <div><strong>Причина отказа:</strong> {{ detailModal.rejectReason }}</div>
              </div>

              <!-- Info grid -->
              <div class="detail-info-grid">
                <div class="detail-info-cell">
                  <span class="dil">Тип</span>
                  <span class="div">{{ TYPE_LABELS[detailModal.type] }}</span>
                </div>
                <div class="detail-info-cell">
                  <span class="dil">Дата и время</span>
                  <span class="div">{{ detailModal.date }} в {{ detailModal.time }}</span>
                </div>
                <div class="detail-info-cell">
                  <span class="dil">Длительность</span>
                  <span class="div">{{ detailModal.duration }} мин</span>
                </div>
                <div class="detail-info-cell">
                  <span class="dil">Группа</span>
                  <span class="div">{{ detailModal.group || '—' }}</span>
                </div>
                <div class="detail-info-cell">
                  <span class="dil">Корпус / Аудитория</span>
                  <span class="div">{{ detailModal.building || '—' }} / {{ detailModal.room || '—' }}</span>
                </div>
              </div>

              <!-- People -->
              <div v-if="detailModal.loadingParts" class="parts-loading">
                <div class="spinner-sm" /><span>Загрузка участников…</span>
              </div>
              <div v-else class="detail-people">
                <div class="detail-people-col">
                  <span class="dil">{{ detailModal.type === 'commission' ? 'Преподаватели' : 'Преподаватель' }}</span>
                  <div class="detail-tags">
                    <span v-for="t in detailModal.teachers" :key="t" class="tag">{{ t }}</span>
                    <span v-if="!detailModal.teachers.length" class="div">—</span>
                  </div>
                </div>
                <div class="detail-people-col">
                  <span class="dil">Студенты ({{ detailModal.students.length }})</span>
                  <div class="detail-tags">
                    <template v-if="detailModal.students.length">
                      <span
                        v-for="s in (studentsExpanded ? detailModal.students : detailModal.students.slice(0, 5))"
                        :key="s" class="tag tag--student"
                      >{{ s }}</span>
                      <button
                        v-if="detailModal.students.length > 5"
                        class="tag-more"
                        @click="studentsExpanded = !studentsExpanded"
                      >{{ studentsExpanded ? 'Скрыть' : `+ ещё ${detailModal.students.length - 5}` }}</button>
                    </template>
                    <span v-else class="div">—</span>
                  </div>
                </div>
              </div>

              <!-- Description -->
              <div v-if="detailModal.description" class="detail-description">
                <span class="dil">Описание</span>
                <p class="div">{{ detailModal.description }}</p>
              </div>

            </div>

            <div class="modal-foot">
              <button class="btn-outline" @click="closeDetail">Закрыть</button>
            </div>

          </div>
        </div>
      </Transition>
    </Teleport>

  </div>
</template>

<style scoped>
@import url('https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600;700&display=swap');

*, *::before, *::after { box-sizing: border-box; }

.teacher-req-root {
  --bg:        #f3f4f7;
  --card:      #ffffff;
  --ink:       #1a1d24;
  --ink-soft:  #6b7280;
  --line:      #d7d9e0;
  --brand:     #3b3fe0;
  --brand-ink: #2a2e9e;
  --radius:    10px;
  --shadow:    0 2px 8px rgba(20,22,60,.07);
  --ease:      cubic-bezier(.2,.7,.2,1);

  min-height: 100dvh;
  font-family: 'Inter', system-ui, sans-serif;
  color: var(--ink);
  -webkit-font-smoothing: antialiased;
}

.page-wrap { min-height: 100dvh; background: var(--bg); display: flex; flex-direction: column; }

.main { flex: 1; padding: 24px; display: flex; justify-content: center; }

.content-wrap { width: 100%; display: flex; flex-direction: column; gap: 20px; }

/* ── Tab switcher ── */
.page-tabs {
  display: flex; gap: 6px;
  background: var(--card); border-radius: 14px; padding: 6px;
  box-shadow: var(--shadow);
}
.tab-btn {
  flex: 1; height: 44px; border: none; border-radius: 10px;
  font: 600 13px/1 'Inter', sans-serif; color: var(--ink-soft); background: transparent;
  cursor: pointer; display: flex; align-items: center; justify-content: center; gap: 8px;
  transition: background .2s var(--ease), color .2s var(--ease), box-shadow .2s var(--ease);
  position: relative;
}
.tab-btn svg { width: 16px; height: 16px; flex-shrink: 0; }
.tab-btn.active {
  background: linear-gradient(135deg, #2b5cff 0%, #5b3bd9 55%, #8b3df0 100%);
  color: #fff;
  box-shadow: 0 4px 14px -4px rgba(91,59,217,.5);
}
.tab-btn:not(.active):hover { background: rgba(59,63,224,.06); color: var(--brand); }
.tab-badge {
  display: inline-flex; align-items: center; justify-content: center;
  min-width: 20px; height: 20px; padding: 0 5px; border-radius: 10px;
  background: rgba(245,158,11,.25); color: #b45309;
  font: 700 11px/1 'Inter', sans-serif;
}
.tab-btn.active .tab-badge { background: rgba(255,255,255,.25); color: #fff; }

/* ── Section card ── */
.section-card {
  background: var(--card); border-radius: var(--radius);
  box-shadow: var(--shadow); padding: 24px;
}
.section-title {
  font-family: 'Gerhaus', 'Inter', sans-serif;
  font-size: 15px; font-weight: 600; color: #3C38B6; margin: 0 0 20px;
}

/* ── Table header ── */
.table-header {
  display: flex; align-items: center; justify-content: space-between;
  margin-bottom: 16px; gap: 12px; flex-wrap: wrap;
}
.filter-select {
  appearance: none; height: 36px; padding: 0 32px 0 12px;
  border: 1.5px solid var(--line); border-radius: var(--radius);
  background: #fff url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='16' height='16' viewBox='0 0 24 24' fill='none' stroke='%236b7280' stroke-width='2' stroke-linecap='round'%3E%3Cpath d='M6 9l6 6 6-6'/%3E%3C/svg%3E") no-repeat right 8px center;
  font: 13px/1 'Inter', sans-serif; color: var(--ink); cursor: pointer; outline: none;
  transition: border-color .2s;
}
.filter-select:focus { border-color: var(--brand); }

/* ── Table ── */
.table-wrap {
  overflow: auto; border: 1px solid var(--line); border-radius: var(--radius);
}
.data-table { width: 100%; border-collapse: collapse; font: 13px/1.4 'Inter', sans-serif; }
.head-row th {
  position: sticky; top: 0; z-index: 2;
  background: #f8f9fb; padding: 10px 14px;
  font: 600 12px/1 'Inter', sans-serif; color: var(--ink-soft);
  text-align: left; white-space: nowrap; border-bottom: 1px solid var(--line);
}
.data-table tbody tr { transition: background .12s; }
.data-table tbody tr:hover { background: rgba(59,63,224,.03); }
.data-table td { padding: 11px 14px; border-bottom: 1px solid var(--line); color: var(--ink); vertical-align: middle; text-align: left; }
.data-table tbody tr:last-child td { border-bottom: none; }
.td-num     { color: var(--ink-soft); width: 40px; }
.td-subject { font-weight: 500; }
.td-nowrap  { white-space: nowrap; }
.td-soft    { color: var(--ink-soft); }
.empty-row  { text-align: center; color: var(--ink-soft); padding: 36px !important; }
.empty-cell { display: flex; flex-direction: column; align-items: center; gap: 8px; }
.btn-link   { background: none; border: none; cursor: pointer; color: var(--brand); font: 500 13px/1 'Inter', sans-serif; text-decoration: underline; padding: 0; }

.table-header-actions { display: flex; align-items: center; gap: 10px; }
.btn-sm-primary {
  display: inline-flex; align-items: center; gap: 6px;
  height: 36px !important; padding: 0 16px !important; font-size: 13px !important;
}
.btn-sm-primary svg { width: 14px; height: 14px; }

/* ── Action buttons ── */
.action-btns { display: flex; gap: 6px; }
.btn-sm { height: 30px !important; padding: 0 12px !important; font-size: 12px !important; }

/* ── Status badges ── */
.status-badge {
  display: inline-block; padding: 3px 10px; border-radius: 20px;
  font: 600 11px/1.4 'Inter', sans-serif; white-space: nowrap;
}
.status-pending  { background: rgba(245,158,11,.12); color: #b45309; }
.status-approved { background: rgba(16,185,129,.12);  color: #065f46; }
.status-rejected { background: rgba(220,38,38,.10);   color: #b91c1c; }

/* ── Real API submit form extras ── */
.loading-hint { font: 13px/1.5 'Inter', sans-serif; color: var(--ink-soft); padding: 10px 0; }

.current-values {
  background: var(--bg); border-radius: 10px; padding: 14px 16px;
  display: flex; flex-direction: column; gap: 8px;
}
.cv-label { font: 600 11px/1 'Inter', sans-serif; color: var(--ink-soft); text-transform: uppercase; letter-spacing: .05em; }
.cv-grid  { display: flex; flex-wrap: wrap; gap: 12px 24px; }
.cv-item  { display: flex; flex-direction: column; gap: 3px; }
.cv-key   { font: 500 11px/1 'Inter', sans-serif; color: var(--ink-soft); }
.cv-val   { font: 600 13px/1 'Inter', sans-serif; color: var(--ink); }

.changes-header {
  font: 600 12px/1 'Inter', sans-serif; color: var(--ink-soft);
  text-transform: uppercase; letter-spacing: .05em;
  padding-bottom: 4px; border-bottom: 1px solid var(--line);
}

/* ── Buttons ── */
.btn-primary {
  display: inline-flex; align-items: center; gap: 6px;
  padding: 0 18px; height: 40px; border: none; border-radius: var(--radius);
  background: linear-gradient(135deg, #2b5cff 0%, #5b3bd9 55%, #8b3df0 100%);
  color: #fff; font: 600 13px/1 'Inter', sans-serif; cursor: pointer;
  box-shadow: 0 6px 18px -6px rgba(91,59,217,.55);
  transition: transform .2s var(--ease), box-shadow .2s var(--ease);
}
.btn-primary:hover { transform: scale(1.03); box-shadow: 0 4px 10px -5px rgba(91,59,217,.7); }
.btn-primary svg { width: 15px; height: 15px; }

.btn-outline {
  padding: 0 18px; height: 40px;
  background: #fff; border: 1.5px solid #c5c7d4; border-radius: var(--radius);
  font: 600 13px/1 'Inter', sans-serif; color: var(--ink); cursor: pointer;
  box-shadow: 0 1px 4px rgba(20,22,60,.08);
  transition: border-color .15s, color .15s, box-shadow .15s;
}
.btn-outline:hover { border-color: var(--brand); color: var(--brand); box-shadow: 0 2px 10px rgba(59,63,224,.14); }

/* ── Modal overlay ── */
.modal-overlay {
  position: fixed; inset: 0; z-index: 400;
  background: rgba(10,12,30,.5);
  backdrop-filter: blur(3px); -webkit-backdrop-filter: blur(3px);
  display: flex; align-items: center; justify-content: center;
  padding: 20px;
  /* CSS-переменные для teleport-контента (выходит за пределы .teacher-req-root) */
  --bg:        #f3f4f7;
  --card:      #ffffff;
  --ink:       #1a1d24;
  --ink-soft:  #6b7280;
  --line:      #d7d9e0;
  --brand:     #3b3fe0;
  --brand-ink: #2a2e9e;
  --radius:    10px;
  --shadow:    0 2px 8px rgba(20,22,60,.07);
  --ease:      cubic-bezier(.2,.7,.2,1);
  font-family: 'Inter', system-ui, sans-serif;
}

/* ── Modal base ── */
.modal {
  background: var(--card); border-radius: 16px;
  box-shadow: 0 24px 64px -12px rgba(10,12,30,.3);
  width: 100%; display: flex; flex-direction: column; overflow: hidden;
  max-height: 90vh;
}
.modal--detail { max-width: 520px; }
.modal--edit   { max-width: 720px; }

.modal-head {
  display: flex; align-items: center; justify-content: space-between;
  padding: 18px 20px; border-bottom: 1px solid var(--line); flex-shrink: 0;
}
.modal-title {
  font-family: 'Gerhaus', 'Inter', sans-serif;
  font-size: 15px; font-weight: 700; color: #3C38B6;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: calc(100% - 48px);
}
.modal-close {
  width: 32px; height: 32px; border-radius: 8px; flex-shrink: 0;
  background: none; border: none; cursor: pointer;
  display: grid; place-items: center; color: var(--ink-soft);
  transition: background .15s, color .15s;
}
.modal-close:hover { background: var(--bg); color: var(--ink); }
.modal-close svg { width: 16px; height: 16px; }

.modal-body { flex: 1; overflow-y: auto; padding: 20px; }
.modal-body::-webkit-scrollbar { width: 4px; }
.modal-body::-webkit-scrollbar-thumb { background: var(--line); border-radius: 4px; }
.modal-body--form { padding: 20px 20px 4px; }

.modal-foot {
  display: flex; justify-content: flex-end; gap: 10px;
  padding: 14px 20px; border-top: 1px solid var(--line); flex-shrink: 0;
}

/* ── Detail modal content ── */
.detail-hero {
  display: flex; align-items: center; gap: 14px;
  padding: 14px 16px; border-radius: 12px; margin-bottom: 18px;
}
.hero-pending  { background: rgba(245,158,11,.08); border: 1px solid rgba(245,158,11,.2); }
.hero-approved { background: rgba(16,185,129,.08); border: 1px solid rgba(16,185,129,.2); }
.hero-rejected { background: rgba(220,38,38,.06);  border: 1px solid rgba(220,38,38,.15); }

.detail-hero-icon {
  width: 42px; height: 42px; border-radius: 50%;
  display: grid; place-items: center; flex-shrink: 0;
}
.hero-pending  .detail-hero-icon { background: rgba(245,158,11,.15); color: #b45309; }
.hero-approved .detail-hero-icon { background: rgba(16,185,129,.18);  color: #065f46; }
.hero-rejected .detail-hero-icon { background: rgba(220,38,38,.12);   color: #b91c1c; }
.detail-hero-icon svg { width: 20px; height: 20px; }

.detail-hero-status { font: 700 14px/1 'Inter', sans-serif; color: var(--ink); margin-bottom: 4px; }
.detail-hero-date   { font: 12px/1 'Inter', sans-serif; color: var(--ink-soft); }

.reject-banner {
  display: flex; align-items: flex-start; gap: 10px;
  background: rgba(220,38,38,.06); border: 1px solid rgba(220,38,38,.2);
  border-radius: 10px; padding: 12px 14px;
  font: 13px/1.5 'Inter', sans-serif; color: #b91c1c; margin-bottom: 16px;
}
.reject-banner svg { width: 16px; height: 16px; flex-shrink: 0; margin-top: 1px; }

.detail-info-grid {
  display: grid; grid-template-columns: 1fr 1fr;
  gap: 0; border: 1px solid var(--line); border-radius: 10px; overflow: hidden;
  margin-bottom: 16px;
}
.detail-info-cell {
  display: flex; flex-direction: column; gap: 4px;
  padding: 12px 14px; border-bottom: 1px solid var(--line);
  border-right: 1px solid var(--line);
}
.detail-info-cell:nth-child(2n) { border-right: none; }
.detail-info-cell:nth-last-child(-n+2) { border-bottom: none; }

.detail-people {
  display: grid; grid-template-columns: 1fr 1fr;
  gap: 12px; margin-bottom: 16px;
}
.detail-people-col { display: flex; flex-direction: column; gap: 8px; }
.detail-tags { display: flex; flex-wrap: wrap; gap: 6px; }

.detail-description {
  display: flex; flex-direction: column; gap: 6px;
  padding: 12px 14px; background: var(--bg); border-radius: 10px;
}
.detail-description .div { margin: 0; white-space: pre-wrap; }

.dil {
  font: 600 11px/1 'Inter', sans-serif;
  color: var(--ink-soft); text-transform: uppercase; letter-spacing: .05em;
}
.div { font: 13px/1.5 'Inter', sans-serif; color: var(--ink); }

/* ── Transition ── */
.modal-enter-active { transition: opacity .2s var(--ease); }
.modal-leave-active { transition: opacity .18s var(--ease); }
.modal-enter-from, .modal-leave-to { opacity: 0; }
.modal-enter-active .modal { transition: transform .25s var(--ease); }
.modal-leave-active  .modal { transition: transform .2s  var(--ease); }
.modal-enter-from .modal, .modal-leave-to .modal { transform: scale(.96) translateY(12px); }

/* ── Participants loading / expand ── */
.parts-loading {
  display: flex; align-items: center; gap: 8px;
  font: 12px/1 'Inter', sans-serif; color: var(--ink-soft);
  padding: 4px 0; margin-bottom: 16px;
}
.spinner-sm {
  width: 16px; height: 16px; border-radius: 50%;
  border: 2px solid var(--line); border-top-color: var(--brand);
  animation: spin .8s linear infinite; flex-shrink: 0;
}
.tag-more {
  display: inline-flex; align-items: center; padding: 4px 10px;
  background: none; border: 1.5px dashed var(--line); border-radius: 20px;
  color: var(--ink-soft); font: 500 12px/1.4 'Inter', sans-serif;
  cursor: pointer; transition: border-color .15s, color .15s;
}
.tag-more:hover { border-color: var(--brand); color: var(--brand); }

.btn-add-group {
  height: 38px; padding: 0 14px; flex-shrink: 0;
  border: 1.5px solid var(--line); border-radius: var(--radius);
  background: #fff; font: 600 13px/1 'Inter', sans-serif; color: var(--ink-soft);
  cursor: pointer; white-space: nowrap;
  transition: border-color .15s, color .15s, background .15s;
}
.btn-add-group:hover { border-color: #10b981; color: #065f46; background: rgba(16,185,129,.07); }

/* ── Responsive ── */
@media (max-width: 640px) {
  .main { padding: 16px; }
  .detail-info-grid { grid-template-columns: 1fr; }
  .detail-info-cell { border-right: none !important; }
  .detail-info-cell:last-child { border-bottom: none; }
  .detail-people { grid-template-columns: 1fr; }
}
</style>
