import { useCallback, useEffect, useRef, useState } from 'react'
import {
  Badge, Button, Card, EmptyState, IconTrash, ListRow, ToastViewport,
  UnavailableNotice, useConfirm,
} from '@glimstone/react'
import { addToast, pauseToast, removeToast, resumeToast, type ToastEntry, type ToastSeverity } from '@glimstone/core'
import { act, duration, fetchBank, type Action, type Bank, type Preview } from './api'

const POLL_MS = 5000
// Button passes these on to its link, so a preview opens beside the bank.
const newTab = { target: '_blank', rel: 'noreferrer' }

const done: Record<Action, (name: string) => string> = {
  keep: (n) => `${n} is kept.`,
  unkeep: (n) => `${n} goes back to the reaper.`,
  restart: (n) => `${n} restarted.`,
  remove: (n) => `${n} is removed.`,
}

function stateBadge(state: string) {
  switch (state) {
    case 'running': return <Badge tone="ok">Running</Badge>
    case 'restarting': return <Badge tone="warn">Restarting</Badge>
    case 'exited': case 'dead': return <Badge tone="fail">Stopped</Badge>
    default: return <Badge tone="muted">{state.charAt(0).toUpperCase() + state.slice(1)}</Badge>
  }
}

function useToasts() {
  const [toasts, setToasts] = useState<ToastEntry[]>([])
  const next = useRef(0)
  useEffect(() => {
    const t = setInterval(() => {
      const now = Date.now()
      setToasts((list) => list.some((x) => x.expiresAt !== null && x.expiresAt <= now)
        ? list.filter((x) => x.expiresAt === null || x.expiresAt > now)
        : list)
    }, 250)
    return () => clearInterval(t)
  }, [])
  const show = useCallback((message: string, severity: ToastSeverity) => {
    setToasts((list) => addToast(list, { id: String(next.current++), message, severity }, Date.now()))
  }, [])
  const viewport = (
    <ToastViewport
      toasts={toasts}
      dismissLabel="Dismiss"
      onDismiss={(id) => setToasts((l) => removeToast(l, id))}
      onMouseEnter={(id) => setToasts((l) => pauseToast(l, id, Date.now()))}
      onMouseLeave={(id) => setToasts((l) => resumeToast(l, id, Date.now()))}
      onFocus={(id) => setToasts((l) => pauseToast(l, id, Date.now()))}
      onBlur={(id) => setToasts((l) => resumeToast(l, id, Date.now()))}
    />
  )
  return { show, viewport }
}

export function App() {
  const [bank, setBank] = useState<Bank | null>(null)
  const [offline, setOffline] = useState<string | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  // The server's clock decides how old a preview is, so a browser that runs
  // ahead does not show the reaper as late.
  const [skew, setSkew] = useState(0)
  const [, tick] = useState(0)
  const { show, viewport } = useToasts()
  const { confirm, confirmDialog } = useConfirm({ title: 'Confirm', cancel: 'Cancel', confirm: 'Remove' })

  const load = useCallback(async () => {
    try {
      const b = await fetchBank()
      setSkew(Date.parse(b.now) - Date.now())
      setBank(b)
      setOffline(null)
    } catch (e) {
      setOffline(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    load()
    const poll = setInterval(load, POLL_MS)
    const clock = setInterval(() => tick((n) => n + 1), 30000)
    return () => { clearInterval(poll); clearInterval(clock) }
  }, [load])

  async function run(p: Preview, action: Action) {
    if (action === 'remove') {
      const ok = await confirm(`Remove ${p.name}? Its container and anonymous volumes go with it.`, {
        confirmLabel: 'Remove', confirmGlyph: <IconTrash />,
      })
      if (!ok) return
    }
    setBusy(`${p.name}:${action}`)
    try {
      await act(p.name, action)
      show(done[action](p.name), 'success')
    } catch (e) {
      show(e instanceof Error ? e.message : String(e), 'fail')
    } finally {
      setBusy(null)
      load()
    }
  }

  const now = Date.now() + skew
  const lifetime = bank ? duration(bank.maxAge * 1000) : ''

  return (
    <main className="bank">
      <header className="bank-head">
        <img className="bank-mark" src="./favicon.svg" alt="" />
        <div>
          <h1>Test bank</h1>
          {bank && (
            <p className="bank-lead">
              Each preview answers at <code>{bank.scheme}://&lt;name&gt;.{bank.domain}/</code>. The reaper removes
              anything older than {lifetime} that is not kept and looks every {duration(bank.sweepEvery * 1000)}.
            </p>
          )}
        </div>
      </header>

      {offline && (
        <UnavailableNotice title="The test bank does not answer" reason={`${offline}. The page tries again every few seconds.`} />
      )}
      {bank?.engine && (
        <UnavailableNotice title="The Docker engine inside TrialYard does not answer" reason={bank.engine} />
      )}

      {bank && (
        <Card title="Previews" hint={`Everything in TrialYard's own engine, newest first. Kept previews stay past the ${lifetime}.`}>
          {bank.previews.length === 0 ? (
            <EmptyState
              nested
              title="No previews yet"
              hint="Start one from the server with docker exec TrialYard testbank run <name> <image> [port]."
            />
          ) : (
            <div className="bank-rows">
              {bank.previews.map((p) => {
                const age = duration(now - Date.parse(p.created))
                const left = p.expires ? `${duration(Date.parse(p.expires) - now)} left` : null
                const meta = [p.url, p.image, `${age} old`, left].filter(Boolean).join('  ·  ')
                const isBusy = (a: Action) => busy === `${p.name}:${a}`
                return (
                  <ListRow
                    key={p.name}
                    name={p.name}
                    meta={meta}
                    steady
                    badges={<>
                      {stateBadge(p.state)}
                      {p.kept && <Badge tone="active" title={p.pinned ? 'Kept by its trialyard.keep label' : undefined}>Kept</Badge>}
                    </>}
                    actions={<>
                      {p.url && <Button label="Open" labelKey={null} href={p.url} title={p.url} {...newTab} />}
                      {p.kept ? (
                        <Button
                          label="Unkeep" labelKey={null} busy={isBusy('unkeep')}
                          disabled={p.pinned}
                          title={p.pinned ? 'Its trialyard.keep label keeps it. Run it again without --keep to let it go.' : `Hand it back to the reaper, which removes it once it is ${lifetime} old`}
                          onClick={() => run(p, 'unkeep')}
                        />
                      ) : (
                        <Button label="Keep" labelKey={null} busy={isBusy('keep')} title="Spare it from the reaper" onClick={() => run(p, 'keep')} />
                      )}
                      <Button label="Restart" labelKey={null} busy={isBusy('restart')} onClick={() => run(p, 'restart')} />
                      <Button label="Remove" labelKey={null} tone="danger" glyph={<IconTrash />} busy={isBusy('remove')} onClick={() => run(p, 'remove')} />
                    </>}
                  />
                )
              })}
            </div>
          )}
        </Card>
      )}

      {bank && (
        <Card title="Log" hint="The last lines of /config/testbank.log">
          {bank.log.length === 0
            ? <p className="bank-quiet">Nothing logged yet.</p>
            : <pre className="bank-log">{bank.log.join('\n')}</pre>}
        </Card>
      )}

      {confirmDialog}
      {viewport}
    </main>
  )
}
