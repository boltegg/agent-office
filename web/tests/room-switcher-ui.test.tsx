// @vitest-environment jsdom
import React from 'react'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import RoomSwitcher from '../src/components/RoomSwitcher'
import { switcherModel } from '../src/roomSwitcher'
import { buildRoomCatalog } from '../src/roomCatalog'
import { openRoomSet } from '../src/roomAccess'
import { OFFICE_ROOM } from '../src/rooms'
import { projectRoomId } from '../src/roomCatalog'

vi.mock('../src/i18n', async importOriginal => {
  const actual = await importOriginal<typeof import('../src/i18n')>()
  return { ...actual, useT: () => (key: string) => key }
})

afterEach(cleanup)

describe('RoomSwitcher project squares', () => {
  it('puts projects and physical rooms in one row, with project names visible and cwd in tooltip', () => {
    const projects = [{ id: 'proj-a', name: 'Design', cwd: '/work/design', order: 3, defaultAgent: 'agy', defaultModel: 'gemini-4-neon-high', members: [] }]
    const catalog = buildRoomCatalog(projects)
    const rooms = switcherModel([], {
      open: new Set([...openRoomSet(undefined, true), projectRoomId('proj-a')]),
      view: OFFICE_ROOM,
      projects,
      roomCatalog: catalog,
    })
    render(<RoomSwitcher rooms={rooms} onSelect={vi.fn()} onSelectProject={vi.fn()} onAddProject={vi.fn()} />)

    const row = screen.getByTestId('room-switcher').querySelector('.plan-row')!
    expect(row.querySelectorAll('.plan-room')).toHaveLength(rooms.filter(room => room.place === 'room').length + 1)
    const proj = screen.getByRole('button', { name: /Design, \/work\/design/ })
    expect(proj.querySelector('.plan-name')?.textContent).toBe('Design')
    expect(proj.getAttribute('title')).toContain('/work/design')
    expect(row.contains(proj)).toBe(true)
    expect(screen.getByTestId('add-project-button')).toBeTruthy()
  })

  it('renders the physical room row when there are no projects', () => {
    const rooms = switcherModel([], { open: openRoomSet(undefined, true), view: OFFICE_ROOM })
    render(<RoomSwitcher rooms={rooms} onSelect={vi.fn()} onSelectProject={vi.fn()} />)
    expect(screen.getAllByRole('button', { name: /people|empty/ })).toHaveLength(rooms.length)
  })
})
