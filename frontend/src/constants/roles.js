const ROLES = {
  STUDENT: { home: '/student', label: 'Студент' },
  TEACHER: { home: '/teacher', label: 'Преподаватель' },
  DEAN: { home: '/dean', label: 'Деканат' },
  ADMIN: { home: '/admin', label: 'Администратор' },
}

function findRole(role) {
  return Object.hasOwn(ROLES, role) ? ROLES[role] : undefined
}

export function getHomeForRole(role, fallback = '/login') {
  return findRole(role)?.home ?? fallback
}

export function getRoleLabel(role) {
  return findRole(role)?.label
}
