import { getUiToken } from './permissions'
import { officeAuthHeaders } from './officeAuth'
import { officeHttpBase } from './serverUrl'
import type { ProjectInfo, TeamMemberInfo, TeamTaskInfo } from './types'

export interface HireModel { id: string; name: string; efforts?: string[]; defaultEffort?: string }
export interface HireAgent { id: string; name: string; available: boolean; models: HireModel[] }
export interface HireRole { id: string; name: string }
export interface HireOptions {
  available: boolean
  reason?: string
  projectId?: string
  projectName?: string
  cwd?: string
  defaultAgent?: string
  defaultModel?: string
  occupiedDeveloperScopes?: string[]
  modelsRefreshing?: boolean
  agents: HireAgent[]
  roles: HireRole[]
}
export interface HireMemberResponse {
  member: TeamMemberInfo
  task?: TeamTaskInfo
}
export interface AssignTaskResponse {
  task: TeamTaskInfo
  member: TeamMemberInfo
}

function authHeaders(method: 'GET' | 'POST' | 'DELETE'): Record<string, string> {
  if (!getUiToken()) throw new Error('unauthorized')
  return officeAuthHeaders({ method: method === 'GET' ? 'GET' : 'POST' })
}

export async function loadProjects(signal?: AbortSignal): Promise<ProjectInfo[]> {
  const response = await fetch(`${officeHttpBase()}/projects`, {
    signal: signal ? AbortSignal.any([AbortSignal.timeout(4000), signal]) : AbortSignal.timeout(4000),
  })
  if (!response.ok) throw new Error(`HTTP ${response.status}`)
  const payload = await response.json() as { projects?: ProjectInfo[] }
  return Array.isArray(payload.projects) ? payload.projects : []
}

export async function createProject(request: {
  cwd: string
  name?: string
  defaultAgent?: string
  defaultModel?: string
}): Promise<{ project: ProjectInfo; created: boolean }> {
  const response = await fetch(`${officeHttpBase()}/projects`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...authHeaders('POST') },
    body: JSON.stringify(request),
    signal: AbortSignal.timeout(10_000),
  })
  const payload = await response.json().catch(() => ({})) as { project?: ProjectInfo; created?: boolean; reason?: string; error?: string }
  if (!response.ok || !payload.project) throw new Error(payload.error || payload.reason || `HTTP ${response.status}`)
  return { project: payload.project, created: Boolean(payload.created) }
}

export async function archiveProject(projectId: string): Promise<{ ok: true } | { ok: false; reason: string }> {
  try {
    const response = await fetch(`${officeHttpBase()}/projects/${encodeURIComponent(projectId)}`, {
      method: 'DELETE',
      headers: authHeaders('DELETE'),
      signal: AbortSignal.timeout(10_000),
    })
    const body = await response.json().catch(() => ({})) as { reason?: string }
    return response.ok ? { ok: true } : { ok: false, reason: body.reason ?? `HTTP ${response.status}` }
  } catch {
    return { ok: false, reason: 'request-failed' }
  }
}

export async function loadHireOptions(projectId?: string, signal?: AbortSignal): Promise<HireOptions> {
  const query = projectId ? `?projectId=${encodeURIComponent(projectId)}` : ''
  const response = await fetch(`${officeHttpBase()}/hire/options${query}`, {
    headers: authHeaders('GET'),
    signal: signal ? AbortSignal.any([AbortSignal.timeout(4000), signal]) : AbortSignal.timeout(4000),
  })
  if (!response.ok) throw new Error(`HTTP ${response.status}`)
  return response.json() as Promise<HireOptions>
}

export async function hireTeamMember(
  projectId: string,
  request: { role: string; name?: string; agent: string; model: string; scope?: string; task?: string },
): Promise<HireMemberResponse> {
  const response = await fetch(`${officeHttpBase()}/projects/${encodeURIComponent(projectId)}/members`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...authHeaders('POST') },
    body: JSON.stringify(request),
    signal: AbortSignal.timeout(25_000),
  })
  const payload = await response.json().catch(() => ({})) as HireMemberResponse & { reason?: string; error?: string }
  if (!response.ok) throw new Error(payload.error || payload.reason || `HTTP ${response.status}`)
  return payload
}

export async function dismissTeamMember(
  projectId: string,
  memberId: string,
): Promise<{ ok: true; resetOnly: boolean } | { ok: false; reason: string }> {
  try {
    const response = await fetch(`${officeHttpBase()}/projects/${encodeURIComponent(projectId)}/members/${encodeURIComponent(memberId)}/dismiss`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...authHeaders('POST') },
      body: JSON.stringify({}),
      signal: AbortSignal.timeout(12_000),
    })
    const body = await response.json().catch(() => ({})) as { ok?: boolean; resetOnly?: boolean; reason?: string }
    return response.ok ? { ok: true, resetOnly: Boolean(body.resetOnly) } : { ok: false, reason: body.reason ?? `HTTP ${response.status}` }
  } catch {
    return { ok: false, reason: 'request-failed' }
  }
}

export async function assignProjectTask(
  projectId: string,
  request: { to?: string; title?: string; task: string; scope?: string },
): Promise<AssignTaskResponse> {
  const response = await fetch(`${officeHttpBase()}/projects/${encodeURIComponent(projectId)}/tasks`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...authHeaders('POST') },
    body: JSON.stringify(request),
    signal: AbortSignal.timeout(25_000),
  })
  const payload = await response.json().catch(() => ({})) as AssignTaskResponse & { reason?: string; error?: string }
  if (!response.ok) throw new Error(payload.error || payload.reason || `HTTP ${response.status}`)
  return payload
}
