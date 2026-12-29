import React, { useEffect, useRef, useState } from 'react'
import { hireTeamMember, loadHireOptions, type HireOptions } from '../hire'
import { useT } from '../i18n'
import '../styles/hire-dialog.css'

export default function HireDialog({ options, onClose, onHired, onOptionsUpdate }: {
  options: HireOptions
  onClose: () => void
  onHired: () => void
  onOptionsUpdate: (options: HireOptions) => void
}) {
  const tr = useT()
  const dialogRef = useRef<HTMLDivElement>(null)
  const onCloseRef = useRef(onClose)
  const onOptionsUpdateRef = useRef(onOptionsUpdate)
  const pollStartedAtRef = useRef<{ projectId: string; at: number } | null>(null)
  const defaultAgentId = options.defaultAgent && options.agents.some(a => a.id === options.defaultAgent)
    ? options.defaultAgent
    : (options.agents[0]?.id ?? '')
  const [agentID, setAgentID] = useState(defaultAgentId)
  const initialAgent = options.agents.find(a => a.id === defaultAgentId) ?? options.agents[0]
  const initialModelId = options.defaultModel && initialAgent?.models.some(m => m.id === options.defaultModel)
    ? options.defaultModel
    : (initialAgent?.models[0]?.id ?? 'default')
  const [modelID, setModelID] = useState(initialModelId)
  const [roleID, setRoleID] = useState(options.roles.find(role => role.id === 'developer')?.id ?? options.roles[0]?.id ?? '')
  const [name, setName] = useState('')
  const [scope, setScope] = useState('')
  const [task, setTask] = useState('')
  const [busy, setBusy] = useState(false)
  const busyRef = useRef(busy)
  const [error, setError] = useState('')

  const selectedAgent = options.agents.find(agent => agent.id === agentID) ?? options.agents[0]
  const selectedAgentID = selectedAgent?.id ?? ''
  const selectedModels = selectedAgent?.models ?? []
  const selectedModel = selectedModels.find(model => model.id === modelID) ?? selectedModels[0]
  const selectedModelID = selectedModel?.id ?? 'default'
  const selectedRoleID = options.roles.some(role => role.id === roleID)
    ? roleID
    : options.roles.find(role => role.id === 'developer')?.id ?? options.roles[0]?.id ?? ''
  const occupiedScopes = options.occupiedDeveloperScopes ?? []
  const scopeRequired = selectedRoleID === 'developer' && occupiedScopes.length > 0

  onCloseRef.current = onClose
  onOptionsUpdateRef.current = onOptionsUpdate
  busyRef.current = busy

  useEffect(() => {
    const nextAgent = options.agents.find(agent => agent.id === agentID) ?? options.agents[0]
    if (nextAgent?.id !== agentID) setAgentID(nextAgent?.id ?? '')
    const nextModel = nextAgent?.models.find(model => model.id === modelID) ?? nextAgent?.models[0]
    if ((nextModel?.id ?? 'default') !== modelID) setModelID(nextModel?.id ?? 'default')
    const nextRole = options.roles.find(role => role.id === roleID)
      ?? options.roles.find(role => role.id === 'developer')
      ?? options.roles[0]
    if ((nextRole?.id ?? '') !== roleID) setRoleID(nextRole?.id ?? '')
  }, [options])

  useEffect(() => {
    const projectId = options.projectId
    if (!options.modelsRefreshing || !projectId) {
      pollStartedAtRef.current = null
      return
    }
    if (pollStartedAtRef.current?.projectId !== projectId) {
      pollStartedAtRef.current = { projectId, at: Date.now() }
    }
    const deadline = pollStartedAtRef.current.at + 12_000
    let active = true
    let timer: number | undefined
    let controller: AbortController | undefined
    const poll = async () => {
      const remaining = deadline - Date.now()
      if (!active || remaining <= 0) return
      controller = new AbortController()
      try {
        const fresh = await loadHireOptions(projectId, controller.signal)
        if (!active || controller.signal.aborted) return
        if (fresh.projectId === projectId) {
          onOptionsUpdateRef.current(fresh)
          if (!fresh.modelsRefreshing) {
            pollStartedAtRef.current = null
            return
          }
        }
      } catch {
        // Keep open dialog intact on transient refresh errors.
      }
      const nextDelay = Math.min(1500, deadline - Date.now())
      if (active && nextDelay > 0) timer = window.setTimeout(() => { void poll() }, nextDelay)
    }
    timer = window.setTimeout(() => { void poll() }, Math.min(1500, deadline - Date.now()))
    return () => {
      active = false
      if (timer !== undefined) window.clearTimeout(timer)
      controller?.abort()
    }
  }, [options.modelsRefreshing, options.projectId])

  useEffect(() => {
    dialogRef.current?.querySelector<HTMLElement>('select')?.focus()
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !busyRef.current) onCloseRef.current()
    }
    const onDown = (event: MouseEvent) => {
      if (!dialogRef.current?.contains(event.target as Node) && !busyRef.current) onCloseRef.current()
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('mousedown', onDown)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('mousedown', onDown)
    }
  }, [])

  const changeAgent = (id: string) => {
    setAgentID(id)
    const next = options.agents.find(agent => agent.id === id)
    setModelID(next?.models[0]?.id ?? 'default')
  }

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    if (!selectedAgent || !selectedRoleID || busyRef.current) return
    if (scopeRequired && !scope.trim()) {
      setError(tr('ui.hire.errors.scope-required'))
      return
    }
    busyRef.current = true
    setBusy(true)
    setError('')
    try {
      if (!options.projectId) throw new Error('project-not-found')
      await hireTeamMember(options.projectId, {
        role: selectedRoleID,
        name: name.trim() || undefined,
        agent: selectedAgent.id,
        model: selectedModelID,
        scope: scope.trim() || undefined,
        task: task.trim() || undefined,
      })
      onHired()
    } catch (err) {
      const reason = err instanceof Error ? err.message : 'hire-failed'
      const translated = tr(`ui.hire.errors.${reason}`)
      setError(translated === `ui.hire.errors.${reason}` ? reason : translated)
      busyRef.current = false
      setBusy(false)
    }
  }

  const roleLabel = (id: string, fallback: string) => {
    const key = `ui.hire.roles.${id}`
    const translated = tr(key)
    return translated === key ? fallback : translated
  }

  const shortcutHint = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
    ? tr('ui.hire.shortcutMac')
    : tr('ui.hire.shortcutOther')

  return (
    <div className="hire-dialog office-popover" role="dialog" aria-modal="false" aria-labelledby="hire-title" ref={dialogRef} data-testid="hire-dialog">
      <div className="op-head">
        <span id="hire-title" className="op-title">{tr('ui.hire.title')}</span>
        <button type="button" className="hire-close op-close" aria-label={tr('ui.hire.close')} onClick={onClose} disabled={busy}>×</button>
      </div>
      <form onSubmit={submit}>
        <section className="sp-section hire-location" aria-label={tr('ui.hire.section.room')}>
          <div className="sp-section-title">{tr('ui.hire.section.room')}</div>
          <div className="sp-row">
            <span className="sp-label">{tr('ui.hire.room')}</span>
            <span className="sp-note hire-room-note" title={options.projectName}>{options.projectName || '—'}</span>
          </div>
          <div className="sp-row">
            <span className="sp-label">{tr('ui.hire.folder')}</span>
            <code className="hire-folder-code" title={options.cwd}>{options.cwd || '—'}</code>
          </div>
        </section>
        <section className="sp-section" aria-label={tr('ui.hire.section.agent')}>
          <div className="sp-section-title">{tr('ui.hire.section.agent')}</div>
          <label className="sp-row">
            <span className="sp-label">{tr('ui.hire.role')}</span>
            <select className="sp-select" value={selectedRoleID} onChange={event => setRoleID(event.target.value)} required>
              {options.roles.map(role => <option key={role.id} value={role.id}>{roleLabel(role.id, role.name)}</option>)}
            </select>
          </label>
          {selectedRoleID === 'developer' && (
            <label className="sp-row">
              <span className="sp-label">{tr('ui.hire.scope')}{scopeRequired ? ' *' : ''}</span>
              <input
                type="text"
                className="sp-select"
                value={scope}
                onChange={event => setScope(event.target.value)}
                placeholder={tr('ui.hire.scopePlaceholder')}
                required={scopeRequired}
              />
            </label>
          )}
          {selectedRoleID === 'developer' && occupiedScopes.length > 0 && (
            <div className="sp-note">{tr('ui.hire.occupiedScopes', { scopes: occupiedScopes.join(', ') })}</div>
          )}
          <label className="sp-row">
            <span className="sp-label">{tr('ui.hire.name')}</span>
            <input
              type="text"
              className="sp-select"
              value={name}
              onChange={event => setName(event.target.value)}
              placeholder={tr('ui.hire.namePlaceholder')}
            />
          </label>
          <label className="sp-row">
            <span className="sp-label">{tr('ui.hire.agent')}</span>
            <select className="sp-select" value={selectedAgentID} onChange={event => changeAgent(event.target.value)} required>
              {options.agents.map(agent => (
                <option key={agent.id} value={agent.id}>
                  {agent.name}{agent.available === false ? ` (${tr('ui.hire.cliMissingShort')})` : ''}
                </option>
              ))}
            </select>
          </label>
          {selectedAgent && selectedAgent.available === false && (
            <p className="hire-error" role="status">{tr('ui.hire.cliMissing', { agent: selectedAgent.name })}</p>
          )}
          <label className="sp-row">
            <span className="sp-label">{tr('ui.hire.model')}</span>
            <select className="sp-select hire-model-select" value={selectedModelID} onChange={event => setModelID(event.target.value)} required>
              {selectedModels.map(model => <option key={model.id} value={model.id}>{model.name}</option>)}
            </select>
          </label>
          <label className="hire-task">
            <span className="sp-label">{tr('ui.hire.task')}</span>
            <textarea
              className="hire-task-input"
              value={task}
              onChange={event => setTask(event.target.value)}
              onKeyDown={event => {
                if (event.key !== 'Enter' || event.nativeEvent.isComposing || !(event.metaKey || event.ctrlKey)) return
                event.preventDefault()
                if (!busyRef.current) event.currentTarget.form?.requestSubmit()
              }}
              maxLength={4000}
              rows={3}
              placeholder={tr('ui.hire.taskHint')}
            />
          </label>
        </section>
        {error && <p className="hire-error" role="alert">{error}</p>}
        <footer className="hire-actions">
          <button type="button" onClick={onClose} disabled={busy}>{tr('ui.hire.cancel')}</button>
          <button type="submit" className="on" disabled={busy || !selectedAgent || !selectedRoleID}>
            {busy ? tr('ui.hire.starting') : <>{tr('ui.hire.submit')}<kbd className="hire-shortcut" aria-hidden="true">{shortcutHint}</kbd></>}
          </button>
        </footer>
      </form>
    </div>
  )
}
