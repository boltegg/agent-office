// @vitest-environment jsdom
import React from 'react'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Agent, SessionInfo } from '../src/types'
import AgentCard from '../src/components/AgentCard'
import { dismissTeamMember } from '../src/hire'

vi.mock('../src/hire', () => ({ dismissTeamMember: vi.fn() }))
vi.mock('../src/i18n', async importOriginal => {
  const actual = await importOriginal<typeof import('../src/i18n')>()
  return { ...actual, useT: () => (key: string) => ({
    'ui.agentCard.dismiss': 'Dismiss',
    'ui.agentCard.confirmDismiss': 'Confirm dismiss?',
    'ui.agentCard.resetChat': 'Reset chat',
    'ui.agentCard.confirmResetChat': 'Confirm reset?',
    'ui.agentCard.dismissBusy': 'Agent is busy: interrupt the turn first.',
    'ui.agentCard.dismissFailed': 'Could not dismiss this teammate.',
  }[key] ?? key) }
})
vi.mock('../src/serverSettings', () => ({ useServerSettings: () => ({ logPrompts: false }) }))

const devAgent = {
  id: 'member-m1', name: 'Dev', type: 'subagent', role: 'developer', state: 'idle',
  position: { x: 10, y: 50 }, targetPosition: { x: 10, y: 50 }, deskPosition: { x: 10, y: 50 },
  room: 'project:p1', assignedRoom: 'project:p1', color: '#2ecc71', emoji: '💻', hiredAt: 1_000,
  projectId: 'p1', memberId: 'm1', assignedScope: 'web/src',
} as Agent
const leadAgent = { ...devAgent, id: 'member-lead', memberId: 'lead', role: 'team-lead', name: 'Team Lead', isDefaultLead: true } as Agent
const sessions: SessionInfo[] = []

describe('AgentCard team member dismissal', () => {
  afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals() })

  it('shows Dismiss only for a trusted project team member and Reset chat for the default lead', () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 404 }))
    const trusted = render(React.createElement(AgentCard, { agentId: devAgent.id, agent: devAgent, sessions, trusted: true, onClose: () => {} }))
    expect(screen.getByRole('button', { name: 'Dismiss' })).toBeTruthy()
    trusted.unmount()
    const untrusted = render(React.createElement(AgentCard, { agentId: devAgent.id, agent: devAgent, sessions, trusted: false, onClose: () => {} }))
    expect(screen.queryByRole('button', { name: 'Dismiss' })).toBeNull()
    untrusted.unmount()
    render(React.createElement(AgentCard, { agentId: leadAgent.id, agent: leadAgent, sessions, trusted: true, onClose: () => {} }))
    expect(screen.getByRole('button', { name: 'Reset chat' })).toBeTruthy()
  })

  it('requires inline confirmation, shows busy error, and auto-closes after successful dismiss', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 404 }))
    const onClose = vi.fn()
    vi.mocked(dismissTeamMember).mockResolvedValueOnce({ ok: false, reason: 'agent-busy' })
    render(React.createElement(AgentCard, { agentId: devAgent.id, agent: devAgent, sessions, trusted: true, onClose }))

    // First click asks for confirmation without calling the API.
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    expect(dismissTeamMember).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Confirm dismiss?' })).toBeTruthy()

    // Second click sends dismiss request.
    fireEvent.click(screen.getByRole('button', { name: 'Confirm dismiss?' }))
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('interrupt the turn first'))
    expect(dismissTeamMember).toHaveBeenCalledWith('p1', 'm1')
    expect(onClose).not.toHaveBeenCalled()

    // Successful non-reset dismiss closes the card.
    vi.mocked(dismissTeamMember).mockResolvedValueOnce({ ok: true, resetOnly: false })
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirm dismiss?' }))
    await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
  })
})
