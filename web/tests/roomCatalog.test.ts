import { describe, expect, it } from 'vitest'
import { OFFICE_ROOM, ROOMS } from '../src/rooms'
import { buildRoomCatalog, getRoom, pruneRoomCatalog, projectRoomId } from '../src/roomCatalog'
import type { ProjectInfo } from '../src/types'

const proj = (id: string, order: number): ProjectInfo => ({
  id,
  name: `Project ${order}`,
  cwd: `/tmp/project-${order}`,
  order,
  defaultAgent: 'agy',
  defaultModel: 'gemini-4-neon-high',
  members: [],
})

describe('Project room catalog', () => {
  it('preserves room object identity when the project catalog is unchanged', () => {
    const first = buildRoomCatalog([proj('p-a', 1), proj('p-b', 2)])
    const second = buildRoomCatalog([proj('p-a', 1), proj('p-b', 2)], first)
    expect(second.get(projectRoomId('p-a'))).toBe(first.get(projectRoomId('p-a')))
    expect(second.get(projectRoomId('p-b'))).toBe(first.get(projectRoomId('p-b')))
  })

  it('creates independent physical rooms from the immutable office template', () => {
    const catalog = buildRoomCatalog([proj('p-a', 1), proj('p-b', 2)])
    const a = getRoom(projectRoomId('p-a'), catalog)
    const b = getRoom(projectRoomId('p-b'), catalog)
    expect(a).toMatchObject({ id: 'project:p-a', projectId: 'p-a', name: 'Project 1', description: '/tmp/project-1' })
    expect(a.furniture).toEqual(ROOMS[OFFICE_ROOM].furniture)
    expect(a.agentSpots).toEqual(ROOMS[OFFICE_ROOM].agentSpots)
    expect(a.furniture).not.toBe(ROOMS[OFFICE_ROOM].furniture)
    expect(a.furniture).not.toBe(b.furniture)
    a.furniture[0].x++
    expect(ROOMS[OFFICE_ROOM].furniture[0].x).not.toBe(a.furniture[0].x)
  })

  it('retains retired definitions until their room is empty', () => {
    const old = buildRoomCatalog([proj('p-a', 1)])
    const retired = buildRoomCatalog([], old)
    expect(retired.has(projectRoomId('p-a'))).toBe(true)
    expect(pruneRoomCatalog(retired, new Set(), new Set()).has(projectRoomId('p-a'))).toBe(false)
    expect(pruneRoomCatalog(retired, new Set(), new Set([projectRoomId('p-a')])).has(projectRoomId('p-a'))).toBe(true)
  })
})
