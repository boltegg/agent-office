// @vitest-environment jsdom
import React from 'react'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import HireDialog from '../src/components/HireDialog'
import type { HireOptions } from '../src/hire'

const { hireTeamMemberMock, loadHireOptionsMock } = vi.hoisted(() => ({ hireTeamMemberMock: vi.fn(), loadHireOptionsMock: vi.fn() }))
vi.mock('../src/hire', () => ({ hireTeamMember: hireTeamMemberMock, loadHireOptions: loadHireOptionsMock }))

const options: HireOptions = {
  available: true,
  projectId: 'proj_123',
  projectName: 'Studio',
  cwd: '/tmp/project',
  defaultAgent: 'agy',
  defaultModel: 'gemini-4-neon-high',
  occupiedDeveloperScopes: [],
  agents: [
    { id: 'agy', name: 'Antigravity', available: false, models: [
      { id: 'gemini-4-neon-high', name: 'Gemini 4 Neon High' },
    ] },
    { id: 'codex', name: 'Codex', available: true, models: [
      { id: 'model-a', name: 'Model A' },
      { id: 'model-b', name: 'Model B' },
    ] },
  ],
  roles: [
    { id: 'team-lead', name: 'Team Lead' },
    { id: 'manager', name: 'Manager' },
    { id: 'developer', name: 'Developer' },
    { id: 'marketer', name: 'Marketer' },
    { id: 'reviewer', name: 'Code Reviewer' },
    { id: 'tester', name: 'Tester' },
  ],
}
const element = (onClose: () => void, onHired: () => void, hireOptions = options, onOptionsUpdate = vi.fn()) =>
  React.createElement(HireDialog, { options: hireOptions, onClose, onHired, onOptionsUpdate })

describe('HireDialog team member hiring', () => {
  afterEach(() => { cleanup(); vi.useRealTimers() })

  beforeEach(() => {
    hireTeamMemberMock.mockReset().mockResolvedValue({ member: { id: 'm_1' } })
    loadHireOptionsMock.mockReset()
  })

  it('defaults to project agent/model, warns when CLI is missing, and posts role + agent + model', async () => {
    const onClose = vi.fn()
    const onHired = vi.fn()
    render(element(onClose, onHired))
    const dialog = screen.getByRole('dialog')
    expect(dialog.getAttribute('aria-modal')).toBe('false')
    expect(dialog.textContent).toContain('Antigravity CLI was not found')

    const selects = dialog.querySelectorAll('select')
    fireEvent.change(selects[0], { target: { value: 'reviewer' } })
    fireEvent.change(selects[1], { target: { value: 'codex' } })
    fireEvent.change(dialog.querySelectorAll('select')[2], { target: { value: 'model-b' } })

    fireEvent.submit(dialog.querySelector('form')!)
    await waitFor(() => expect(hireTeamMemberMock).toHaveBeenCalledWith('proj_123', {
      role: 'reviewer',
      name: undefined,
      agent: 'codex',
      model: 'model-b',
      scope: undefined,
      task: undefined,
    }))
    expect(onHired).toHaveBeenCalledOnce()
  })

  it('requires a subfolder scope when another developer already exists in the project', async () => {
    const onHired = vi.fn()
    const withDev: HireOptions = { ...options, occupiedDeveloperScopes: ['web/src'] }
    render(element(() => {}, onHired, withDev))
    const dialog = screen.getByRole('dialog')
    expect(dialog.textContent).toContain('web/src')

    fireEvent.submit(dialog.querySelector('form')!)
    expect(hireTeamMemberMock).not.toHaveBeenCalled()

    const scopeInput = dialog.querySelector('input[placeholder="e.g. web/src"]') as HTMLInputElement
    fireEvent.change(scopeInput, { target: { value: 'internal/state' } })
    fireEvent.submit(dialog.querySelector('form')!)
    await waitFor(() => expect(hireTeamMemberMock).toHaveBeenCalledWith('proj_123', {
      role: 'developer',
      name: undefined,
      agent: 'agy',
      model: 'gemini-4-neon-high',
      scope: 'internal/state',
      task: undefined,
    }))
    expect(onHired).toHaveBeenCalledOnce()
  })

  it('polls the same project until models finish refreshing and ignores another project', async () => {
    vi.useFakeTimers()
    const update = vi.fn()
    loadHireOptionsMock
      .mockResolvedValueOnce({ ...options, projectId: 'other_proj', modelsRefreshing: false })
      .mockResolvedValueOnce({ ...options, projectId: 'proj_123', modelsRefreshing: false })
    render(element(() => {}, () => {}, { ...options, modelsRefreshing: true }, update))
    await vi.advanceTimersByTimeAsync(1500)
    expect(loadHireOptionsMock).toHaveBeenNthCalledWith(1, 'proj_123', expect.any(AbortSignal))
    expect(update).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1500)
    expect(update).toHaveBeenCalledWith(expect.objectContaining({ projectId: 'proj_123', modelsRefreshing: false }))
  })
})
