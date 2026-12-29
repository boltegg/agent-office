/** Runtime project rooms, derived from (and never written into) static ROOMS. */

import type { ProjectInfo } from './types'
import { HUB_ROOM, OFFICE_ROOM, ROOM_IDS, ROOMS, doorTo, type AgentSpot, type Room, type RoomId, type StaticRoomId, type ProjectRoomId } from './rooms'

export type RoomCatalog = ReadonlyMap<RoomId, Room>

export function projectRoomId(projectId: string): ProjectRoomId {
  return `project:${encodeURIComponent(projectId)}`
}

export function isProjectRoomId(id: RoomId): id is ProjectRoomId {
  return id.startsWith('project:')
}

export function roomIds(catalog?: RoomCatalog): RoomId[] {
  return [...ROOM_IDS, ...(catalog ? [...catalog.keys()].filter(isProjectRoomId) : [])]
}

export function getRoom(id: RoomId, catalog?: RoomCatalog): Room {
  if (isProjectRoomId(id)) {
    const room = catalog?.get(id)
    if (!room) throw new Error(`Unknown project room: ${id}`)
    return room
  }
  return ROOMS[id as StaticRoomId]
}

export function isOfficeLayoutRoom(id: RoomId, catalog?: RoomCatalog): boolean {
  return id === OFFICE_ROOM || (isProjectRoomId(id) && (!catalog || catalog.has(id)))
}

export function doorToRoom(from: RoomId, to: RoomId, catalog?: RoomCatalog): { x: number; y: number } | null {
  if (from === HUB_ROOM && isProjectRoomId(to)) return doorTo(HUB_ROOM, OFFICE_ROOM)
  if (isProjectRoomId(from) && to === HUB_ROOM) return doorTo(OFFICE_ROOM, HUB_ROOM)
  return getRoom(from, catalog).connections.find(connection => connection.toRoom === to)?.position ?? null
}

export function findSpotInRoom(roomId: RoomId, spotId: string | undefined, catalog?: RoomCatalog): { room: RoomId; spot: AgentSpot } | null {
  if (!spotId) return null
  const spot = getRoom(roomId, catalog).agentSpots.find(candidate => candidate.id === spotId)
  return spot ? { room: roomId, spot } : null
}

export function getFreeSpotInRoom(roomId: RoomId, taken: ReadonlySet<string>, type?: AgentSpot['type'], catalog?: RoomCatalog): AgentSpot | null {
  return getRoom(roomId, catalog).agentSpots.find(spot => (!type || spot.type === type) && !taken.has(spot.id)) ?? null
}

/** Build active project rooms while retaining removed-room definitions needed by agents still exiting. */
export function buildRoomCatalog(projects: readonly ProjectInfo[], previous?: RoomCatalog): Map<RoomId, Room> {
  const catalog = new Map<RoomId, Room>()
  const activeIds = new Set(projects.map(project => project.id))
  for (const [id, room] of previous ?? []) {
    if (isProjectRoomId(id) && room.projectId && !activeIds.has(room.projectId)) catalog.set(id, room)
  }
  const template = ROOMS[OFFICE_ROOM]
  for (const project of projects) {
    const id = projectRoomId(project.id)
    const existing = previous?.get(id)
    if (existing?.projectId === project.id && existing.name === project.name && existing.description === project.cwd) {
      catalog.set(id, existing)
      continue
    }
    const clone: Room = {
      ...template,
      id,
      name: project.name,
      description: project.cwd,
      projectId: project.id,
      furniture: template.furniture.map(item => ({ ...item })),
      connections: template.connections.map(connection => ({ ...connection, position: { ...connection.position }, door: connection.door ? { ...connection.door } : undefined })),
      agentSpots: template.agentSpots.map(spot => ({ ...spot })),
      entryPoint: { ...template.entryPoint },
      walkableArea: template.walkableArea?.map(point => ({ ...point })),
      waypoints: template.waypoints?.map(point => ({ ...point, connections: [...point.connections] })),
      landmarks: template.landmarks?.map(landmark => ({ ...landmark })),
    }
    catalog.set(id, clone)
  }
  return catalog
}

/** Drop retired project rooms only after no agent or transfer can still refer to them. */
export function pruneRoomCatalog(catalog: RoomCatalog, liveProjectIds: ReadonlySet<string>, occupiedRoomIds: ReadonlySet<RoomId>): Map<RoomId, Room> {
  return new Map([...catalog].filter(([id, room]) => !isProjectRoomId(id) || liveProjectIds.has(room.projectId ?? '') || occupiedRoomIds.has(id)))
}
