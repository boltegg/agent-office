import React, { useEffect, useRef, useState } from 'react'
import { createProject, loadHireOptions } from '../hire'
import type { ProjectInfo } from '../types'
import { useT } from '../i18n'
import '../styles/hire-dialog.css'

const DEFAULT_AGENT = 'agy'
const DEFAULT_MODEL = 'gemini-4-neon-high'

export default function CreateProjectDialog({ onClose, onCreated }: {
  onClose: () => void
  onCreated: (project: ProjectInfo) => void
}) {
  const tr = useT()
  const dialogRef = useRef<HTMLDivElement>(null)
  const onCloseRef = useRef(onClose)
  onCloseRef.current = onClose
  const [cwd, setCwd] = useState('')
  const [name, setName] = useState('')
  const [agent, setAgent] = useState(DEFAULT_AGENT)
  const [model, setModel] = useState(DEFAULT_MODEL)
  const [agents, setAgents] = useState<Array<{ id: string; name: string; available: boolean }>>([
    { id: 'agy', name: 'Antigravity', available: true },
    { id: 'claude', name: 'Claude Code', available: true },
    { id: 'codex', name: 'Codex', available: true },
    { id: 'gemini', name: 'Gemini CLI', available: true },
  ])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    loadHireOptions().then(opts => {
      if (!active || !opts.agents?.length) return
      setAgents(opts.agents.map(a => ({ id: a.id, name: a.name, available: a.available })))
    }).catch(() => { /* fallback list stays visible */ })
    return () => { active = false }
  }, [])

  useEffect(() => {
    dialogRef.current?.querySelector<HTMLInputElement>('input')?.focus()
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !busy) onCloseRef.current()
    }
    const onDown = (event: MouseEvent) => {
      if (!dialogRef.current?.contains(event.target as Node) && !busy) onCloseRef.current()
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('mousedown', onDown)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('mousedown', onDown)
    }
  }, [busy])

  const selectedAgent = agents.find(a => a.id === agent)

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    const trimmedCwd = cwd.trim()
    if (!trimmedCwd || busy) return
    setBusy(true)
    setError('')
    try {
      const res = await createProject({
        cwd: trimmedCwd,
        name: name.trim() || undefined,
        defaultAgent: agent.trim() || DEFAULT_AGENT,
        defaultModel: model.trim() || DEFAULT_MODEL,
      })
      onCreated(res.project)
    } catch (err) {
      setError(err instanceof Error ? err.message : tr('ui.project.errors.generic'))
      setBusy(false)
    }
  }

  return (
    <div className="hire-dialog office-popover" role="dialog" aria-modal="false" aria-labelledby="create-project-title" ref={dialogRef} data-testid="create-project-dialog">
      <div className="op-head">
        <span id="create-project-title" className="op-title">{tr('ui.project.title')}</span>
        <button type="button" className="hire-close op-close" aria-label={tr('ui.project.close')} onClick={onClose} disabled={busy}>×</button>
      </div>
      <form onSubmit={submit}>
        <section className="sp-section">
          <label className="sp-row">
            <span className="sp-label">{tr('ui.project.cwd')}</span>
            <input
              type="text"
              className="sp-select"
              value={cwd}
              onChange={e => setCwd(e.target.value)}
              placeholder="/path/to/repo"
              required
            />
          </label>
          <label className="sp-row">
            <span className="sp-label">{tr('ui.project.name')}</span>
            <input
              type="text"
              className="sp-select"
              value={name}
              onChange={e => setName(e.target.value)}
              placeholder={tr('ui.project.namePlaceholder')}
            />
          </label>
          <label className="sp-row">
            <span className="sp-label">{tr('ui.project.defaultAgent')}</span>
            <select className="sp-select" value={agent} onChange={e => setAgent(e.target.value)}>
              {agents.map(a => (
                <option key={a.id} value={a.id}>
                  {a.name}{a.available === false ? ` (${tr('ui.hire.cliMissingShort')})` : ''}
                </option>
              ))}
            </select>
          </label>
          {selectedAgent && selectedAgent.available === false && (
            <p className="hire-error" role="status">{tr('ui.hire.cliMissing', { agent: selectedAgent.name })}</p>
          )}
          <label className="sp-row">
            <span className="sp-label">{tr('ui.project.defaultModel')}</span>
            <input
              type="text"
              className="sp-select"
              value={model}
              onChange={e => setModel(e.target.value)}
              placeholder={DEFAULT_MODEL}
            />
          </label>
        </section>
        {error && <p className="hire-error" role="alert">{error}</p>}
        <footer className="hire-actions">
          <button type="button" onClick={onClose} disabled={busy}>{tr('ui.project.cancel')}</button>
          <button type="submit" className="on" disabled={busy || !cwd.trim()}>
            {busy ? tr('ui.project.creating') : tr('ui.project.submit')}
          </button>
        </footer>
      </form>
    </div>
  )
}
