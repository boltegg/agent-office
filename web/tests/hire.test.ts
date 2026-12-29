import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { hireTeamMember, loadHireOptions, dismissTeamMember, createProject } from '../src/hire'
import { setUiToken } from '../src/permissions'

const UI_TOKEN = 'ab'.repeat(24)
const options = { available: true, agents: [], roles: [] }
const memberResp = { member: { id: 'm_1', projectId: 'p_1', name: 'Dev', role: 'developer', isDefaultLead: false, agent: 'claude', model: 'default', status: 'idle', hiredBy: 'user', createdAt: 1 } }
const projectResp = { project: { id: 'p_1', name: 'Demo', cwd: '/tmp/demo', order: 1, defaultAgent: 'agy', defaultModel: 'gemini-4-neon-high', members: [] }, created: true }

describe('project & team API authorization', () => {
  const fetchMock = vi.fn()

  beforeEach(() => {
    setUiToken(null)
    fetchMock.mockReset().mockImplementation(async (input: RequestInfo | URL) => {
      const url = String(input)
      return {
        ok: true,
        json: async () => url.includes('/hire/options') ? options
          : url.includes('/dismiss') ? { ok: true, resetOnly: false }
          : url.includes('/members') ? memberResp
          : projectResp,
      }
    })
    vi.stubGlobal('fetch', fetchMock)
  })

  afterEach(() => {
    setUiToken(null)
    vi.unstubAllGlobals()
  })

  it('sends the UI bearer token to /hire/options on loopback', async () => {
    setUiToken(UI_TOKEN)
    await expect(loadHireOptions()).resolves.toEqual(options)
    expect(fetchMock).toHaveBeenCalledWith(
      'http://127.0.0.1:3334/hire/options',
      expect.objectContaining({ headers: { Authorization: `Bearer ${UI_TOKEN}` } }),
    )
  })

  it('sends the UI bearer token to POST /projects/{id}/members', async () => {
    setUiToken(UI_TOKEN)
    await expect(hireTeamMember('p_1', { role: 'developer', agent: 'claude', model: 'default', scope: 'web/src', task: 'hello' })).resolves.toEqual(memberResp)
    expect(fetchMock).toHaveBeenCalledWith(
      'http://127.0.0.1:3334/projects/p_1/members',
      expect.objectContaining({
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${UI_TOKEN}` },
        body: JSON.stringify({ role: 'developer', agent: 'claude', model: 'default', scope: 'web/src', task: 'hello' }),
      }),
    )
  })

  it('does not send requests until the UI token exists', async () => {
    await expect(loadHireOptions()).rejects.toThrow('unauthorized')
    await expect(hireTeamMember('p_1', { role: 'developer', agent: 'claude', model: 'default' })).rejects.toThrow('unauthorized')
    await expect(createProject({ cwd: '/tmp/demo' })).rejects.toThrow('unauthorized')
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('requests options for the selected project and dismisses a member', async () => {
    setUiToken(UI_TOKEN)
    await loadHireOptions('p_1')
    expect(fetchMock.mock.calls.at(-1)?.[0]).toBe('http://127.0.0.1:3334/hire/options?projectId=p_1')
    await expect(dismissTeamMember('p_1', 'm_1')).resolves.toEqual({ ok: true, resetOnly: false })
    expect(fetchMock.mock.calls.at(-1)?.[0]).toBe('http://127.0.0.1:3334/projects/p_1/members/m_1/dismiss')
  })
})
