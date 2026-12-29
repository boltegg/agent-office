/**
 * roomSwitcher.ts - the floor plan's model: which rooms it lists, who is in each, and which one calls for you.
 *
 * Pure (no React, no DOM, no clock): src/components/RoomSwitcher.tsx draws
 * what this returns and tests/roomSwitcher.test.ts checks it.
 */

import type { Agent, ProjectInfo } from './types'
import { ROOMS, HUB_ROOM, OFFICE_ROOM, type RoomId, type StaticRoomId } from './rooms'
import { getRoom, isProjectRoomId, projectRoomId, type RoomCatalog } from './roomCatalog'
import { roomOf } from './roomTransfer'
import { t } from './i18n'
import { roomName, roomShort } from './roomText'
import { isHardNeedsYou, mainId } from './mainState'

export type RoomMark = 'needs-you' | 'trouble'

export interface PlanDot {
  id: string
  color: string
}

export interface PlanRoom {
  id: string
  projectId?: string
  /** Full cwd or caption, shown to assistive technology and on hover. */
  description?: string
  name: string
  /** Short label on the plan box. */
  short: string
  dots: PlanDot[]
  more: number
  count: number
  mark: RoomMark | null
  current: boolean
  place: 'hub' | 'room'
}

export const MAX_DOTS = 8

export interface SwitcherFacts {
  open: ReadonlySet<RoomId>
  view: RoomId
  projects?: readonly ProjectInfo[]
  pendingSessionIds?: readonly string[]
  /** Project association for pending sessions, including not-yet-seated sessions. */
  pendingProjectBySession?: Readonly<Record<string, string>>
  officeIncident?: boolean
  roomCatalog?: RoomCatalog
}

export function projectSelectionAfterCatalogChange(wanted: string | null, projectIds: readonly string[]): string | null {
  return wanted && projectIds.includes(wanted) ? wanted : null
}

export function planOrder(): StaticRoomId[] {
  return [...ROOMS[HUB_ROOM].connections]
    .sort((a, b) => a.position.x - b.position.x)
    .map(c => c.toRoom as StaticRoomId)
}

function needsYou(agent: Agent, pending: ReadonlySet<string>): boolean {
  if (agent.state === 'completed') return false
  if (agent.mainState === 'needs-you' && isHardNeedsYou(agent.needsYou)) return true
  return !!agent.sessionId && agent.id === mainId(agent.sessionId) && pending.has(agent.sessionId)
}

function inTrouble(agent: Agent): boolean {
  if (agent.state === 'completed') return false
  return agent.mainState === 'error' || !!agent.lastFailed || agent.scene?.kind === 'red'
}

export function switcherModel(agents: readonly Agent[], facts: SwitcherFacts): PlanRoom[] {
  const { open, view } = facts
  if (!open.has(HUB_ROOM)) return []
  const projects = facts.projects ?? []
  const pending = new Set(facts.pendingSessionIds ?? [])
  const seated = new Set(agents.filter(a => a.sessionId && a.id === mainId(a.sessionId)).map(a => a.sessionId!))
  const pendingProjectBySession = facts.pendingProjectBySession ?? {}
  const hasVisibleProject = (id: string) => projects.some(project => project.id === pendingProjectBySession[id])
  const strayCard = [...pending].some(id => !seated.has(id) && !hasVisibleProject(id))

  const officeSide = planOrder().filter(id => id !== OFFICE_ROOM && id !== HUB_ROOM && open.has(id))
  const ids: RoomId[] = [...officeSide, OFFICE_ROOM, ...projects.map(project => projectRoomId(project.id)).filter(id => open.has(id)), HUB_ROOM]
  return ids.map(id => {
    if (!isProjectRoomId(id)) return physicalRoom(agents, id, facts, pending, id === OFFICE_ROOM && strayCard)
    const project = projects.find(item => projectRoomId(item.id) === id)
    const here = agents.filter(agent => roomOf(agent) === id)
    const pendingHere = [...pending].some(sessionId => pendingProjectBySession[sessionId] === project?.id && !seated.has(sessionId))
    const def = getRoom(id, facts.roomCatalog)
    const label = project?.name ?? def.name
    return makeRoom(id, label, here, {
      projectId: project?.id, description: def.description, current: view === id,
    }, pending, pendingHere ? 'needs-you' : undefined, false, here, here)
  })
}

function physicalRoom(agents: readonly Agent[], id: RoomId, facts: SwitcherFacts, pending: ReadonlySet<string>, strayCard: boolean): PlanRoom {
  const here = agents.filter(a => roomOf(a) === id)
  return makeRoom(id, roomName(id), here, { current: id === facts.view }, pending, id === OFFICE_ROOM && facts.officeIncident ? 'trouble' : undefined, id === OFFICE_ROOM && strayCard)
}

function makeRoom(id: string, name: string, here: readonly Agent[], over: { projectId?: string; description?: string; current?: boolean }, pending: ReadonlySet<string>, extraMark?: RoomMark, strayCard = false, dotAgents: readonly Agent[] = here, markAgents: readonly Agent[] = here): PlanRoom {
  const dots = dotAgents.slice(0, MAX_DOTS).map(a => ({ id: a.id, color: a.color }))
  let mark: RoomMark | null = null
  if (markAgents.some(inTrouble) || extraMark === 'trouble') mark = 'trouble'
  if (markAgents.some(a => needsYou(a, pending)) || extraMark === 'needs-you' || strayCard) mark = 'needs-you'
  return {
    id,
    ...over,
    name,
    short: over.projectId ? name.slice(0, 14) : roomShort(id as RoomId),
    dots,
    more: dotAgents.length - dots.length,
    count: dotAgents.length,
    mark,
    current: Boolean(over.current),
    place: id === HUB_ROOM ? 'hub' as const : 'room' as const,
  }
}

export function viewableRoom(wanted: RoomId, open: ReadonlySet<RoomId>): RoomId {
  return open.has(wanted) ? wanted : OFFICE_ROOM
}

export function planRoomLabel(room: PlanRoom): string {
  const people = room.count === 0 ? t('ui.rooms.switcher.empty') : t('ui.rooms.switcher.people', { count: room.count })
  const mark = room.mark === 'needs-you' ? t('ui.rooms.switcher.needsYou') : room.mark === 'trouble' ? t('ui.rooms.switcher.trouble') : ''
  const label = t('ui.rooms.switcher.label', { room: room.description ? `${room.name}, ${room.description}` : room.name, people })
  return label + mark + (room.current ? t('ui.rooms.switcher.inView') : '')
}
