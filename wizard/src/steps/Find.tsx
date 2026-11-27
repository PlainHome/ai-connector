// Find Home Assistant: instances seen on the network (listed, never probed)
// and an address field. Connecting is what the engine checks.
import { useEffect, useId, useRef, useState, type FormEvent } from 'react'
import type { FindConnectResponse, Instance } from '../api/types.ts'
import ErrorNotice from '../components/ErrorNotice.tsx'
import Fold from '../components/Fold.tsx'
import { Check, House, Info, Refresh, Spinner } from '../components/Icons.tsx'
import LinkOut from '../components/LinkOut.tsx'
import StepFrame from '../components/StepFrame.tsx'
import { useApi, useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useReveal } from '../reveal.ts'
import { useCall } from '../useCall.ts'

export default function Find() {
  const { t } = useI18n()
  const client = useApi()
  const { state, refresh } = useWizard()
  const discovery = useCall()
  const connect = useCall()
  const [instances, setInstances] = useState<Instance[] | null>(null)
  const [address, setAddress] = useState('')
  const [result, setResult] = useState<FindConnectResponse | null>(
    state.steps.find === 'done' && state.base_url ? { base_url: state.base_url, onboarded: true } : null,
  )
  const fieldId = useId()
  const hintId = useId()
  const resultRef = useReveal<HTMLDivElement>(result)

  const search = () =>
    discovery.run(async () => {
      const r = await client.discover()
      setInstances(r.instances)
    })

  useEffect(() => {
    if (state.discovery_enabled) void search()
    // Search once when the step opens; "Search again" repeats it.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Where the address of the last try came from, so that "Check again" repeats it the same way.
  const lastFound = useRef(false)
  const tryConnect = (url: string, found: boolean) =>
    connect.run(async () => {
      lastFound.current = found
      setResult(null)
      setResult(await client.findConnect(url, found))
      await refresh()
    })

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (address.trim()) void tryConnect(address.trim(), false)
  }

  const connected = result !== null && result.onboarded
  return (
    <StepFrame lead={<p>{t('ui.find.lead')}</p>} canNext={connected} hintKey="ui.find.hint_next" revealKey={connected ? result : null}>
      {state.discovery_enabled && (
        <section className="block" aria-labelledby="f-found">
          <div className="block-head">
            <h2 id="f-found">{t('ui.find.found_heading')}</h2>
            <button type="button" className="btn small" onClick={() => void search()} disabled={discovery.busy}>
              {discovery.busy ? <Spinner /> : <Refresh />}
              {t('ui.find.search_again')}
            </button>
          </div>
          {/* Windows and macOS may ask about network access when the search starts. */}
          <Fold title={t('ui.find.details_search')}>
            <p>{t('ui.find.network_note')}</p>
          </Fold>
          <div role="status" className="status-line">
            {discovery.busy && t('ui.find.searching')}
            {!discovery.busy && instances?.length === 0 && t('ui.find.none_found')}
          </div>
          {instances && instances.length > 0 && (
            <ul className="choice-list">
              {instances.map((i) => (
                <li key={i.base_url} className="choice">
                  <House className="choice-icon" />
                  <span className="choice-text">
                    <span className="choice-title">{i.name}</span>
                    <span className="choice-sub">
                      {i.version ? t('ui.find.instance_detail', { address: i.base_url, version: i.version }) : i.base_url}
                    </span>
                  </span>
                  <button type="button" className="btn small" onClick={() => void tryConnect(i.base_url, true)} disabled={connect.busy}>
                    {t('ui.find.use_this')}
                    <span className="sr-only">{i.name}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
          <ErrorNotice error={discovery.error} onRetry={() => void search()} readOnly />
        </section>
      )}

      <section className="block" aria-labelledby="f-manual">
        <h2 id="f-manual">{t(state.discovery_enabled ? 'ui.find.manual_heading' : 'ui.find.manual_heading_only')}</h2>
        <form className="field-row" onSubmit={onSubmit}>
          <div className="field">
            <label htmlFor={fieldId}>{t('ui.find.address_label')}</label>
            <input
              id={fieldId}
              type="text"
              inputMode="url"
              autoComplete="url"
              spellCheck={false}
              value={address}
              onChange={(e) => setAddress(e.target.value)}
              placeholder={t('ui.find.address_placeholder')}
            />
            <Fold title={t('ui.find.details_address')}>
              <p id={hintId}>{t('ui.find.address_hint')}</p>
            </Fold>
          </div>
          <button type="submit" className="btn" disabled={connect.busy || !address.trim()}>
            {connect.busy && <Spinner />}
            {t('ui.find.connect')}
          </button>
        </form>
        <div role="status" className="status-line">
          {connect.busy && t('ui.find.connecting')}
        </div>
        <ErrorNotice error={connect.error} readOnly />
        <p className="aside-note">
          <Info />
          {t('ui.find.scope_note')}
        </p>
      </section>


      {result && result.onboarded && (
        <div className="notice notice-ok" ref={resultRef}>
          <Check className="notice-icon" />
          <div className="notice-body">
            <p className="notice-title">{t('ui.find.connected', { address: result.base_url })}</p>
          </div>
        </div>
      )}
      {result && !result.onboarded && (
        <div className="notice notice-warn" ref={resultRef}>
          <Info className="notice-icon" />
          <div className="notice-body">
            <p className="notice-title">{t('ui.find.not_onboarded')}</p>
            <LinkOut href={result.base_url} titleKey="ui.find.not_onboarded_link" descKey="ui.find.not_onboarded_desc" params={{ address: result.base_url }} />
            <button type="button" className="btn small" onClick={() => void tryConnect(result.base_url, lastFound.current)} disabled={connect.busy}>
              <Refresh />
              {t('ui.common.check_again')}
            </button>
          </div>
        </div>
      )}
    </StepFrame>
  )
}
