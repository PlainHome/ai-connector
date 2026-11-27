// Board 5, Control room: black, one signal colour (amber means "look here"), dense tiles.
// Made-up data.
import type { ReactNode } from 'react'
import { useBoardText } from './useBoardText.ts'

function X({ cls, children }: { cls?: string; children: ReactNode }) {
  return <div className={cls ? `bd-x ${cls}` : 'bd-x'}>{children}</div>
}

export default function ControlRoom() {
  const b = useBoardText()
  const more = b('e.more')
  return (
    <div className="bd-board bd-gE">
      <div className="bd-hello">{b('e.hello')}</div>
      <div className="bd-sec"><h3>{b('e.energy')} <em>{more}</em></h3>
        <X cls="bd-full"><b className="bd-num">{'1 255'} <small>{'W'}</small></b>
          <svg viewBox="0 0 200 40" preserveAspectRatio="none" style={{ inlineSize: '100%', blockSize: 32 }}><path d="M0 34 L60 32 70 28 80 30 120 30 130 8 150 12 160 26 200 24" fill="none" stroke="#ffb000" strokeWidth="2" /></svg>
          <span>{b('e.house')}</span></X>
        <div className="bd-two"><X><b className="bd-num">{'9,6'} <small>{'KR'}</small></b><span>{b('e.today')}</span></X><X cls="bd-dim"><b className="bd-num">{'0,98'}</b><span>{b('e.cheapest')}</span></X></div>
      </div>
      <div className="bd-sec"><h3>{b('e.security')} <em>{more}</em></h3>
        <div className="bd-two">
          <X><b>{b('e.locked')}</b><span>{b('e.front')}</span></X><X cls="bd-hot"><b>{b('e.open')}</b><span>{b('e.bedwin')}</span></X>
          <X><b>{b('e.armed')}</b><span>{b('e.night')}</span></X><X><b className="bd-num">{'2'}</b><span>{b('e.cameras')}</span></X>
        </div>
      </div>
      <div className="bd-sec"><h3>{b('e.network')} <em>{more}</em></h3>
        <div className="bd-two">
          <X><b>{b('e.online')}</b><span>{b('e.since')}</span></X><X><b className="bd-num">{'41'}</b><span>{b('e.devices')}</span></X>
          <X><b className="bd-num">{'103'} <small>{'MBIT'}</small></b><span>{b('e.down')}</span></X><X><b className="bd-num">{'37'} <small>{'MBIT'}</small></b><span>{b('e.up')}</span></X>
        </div>
      </div>
      <div className="bd-sec"><h3>{b('e.lights')} <em>{b('e.all')}</em></h3>
        <X cls="bd-full bd-dim"><b>{b('e.lights_on')}</b><span>{b('e.lights_where')}</span></X>
        <div className="bd-two"><X><b>{b('e.off')}</b><span>{b('room.bedroom')}</span></X><X cls="bd-hot"><b>{b('e.on')}</b><span>{b('e.garage')}</span></X></div>
      </div>
      <div className="bd-sec"><h3>{b('e.weather')}</h3>
        <div className="bd-two">
          <X><b className="bd-num">{'9°'}</b><span>{b('e.cloudy')}</span></X><X><b className="bd-num">{'12 %'}</b><span>{b('e.rain')}</span></X>
          <X><b className="bd-num">{'2,8'} <small>{'M/S'}</small></b><span>{b('e.wind')}</span></X><X><b>{b('e.low')}</b><span>{b('e.pollen')}</span></X>
        </div>
      </div>
      <div className="bd-sec"><h3>{b('e.appliances')}</h3>
        <div className="bd-two">
          <X cls="bd-hot"><b>{b('e.binfull')}</b><span>{b('e.vacuum')}</span></X><X><b className="bd-num">{'42'} <small>{'MIN'}</small></b><span>{b('e.dishwasher')}</span></X>
          <X><b>{b('e.done')}</b><span>{b('e.washer')}</span></X><X cls="bd-dim"><b className="bd-num">{'64 %'}</b><span>{b('e.carbat')}</span></X>
        </div>
      </div>
      <div className="bd-sec"><h3>{b('e.around')}</h3>
        <X cls="bd-full bd-hot"><b>{b('e.delays')}</b><span>{b('e.line')}</span></X>
        <div className="bd-two"><X><b className="bd-num">{'22'} <small>{'MIN'}</small></b><span>{b('e.drive')}</span></X><X><b className="bd-num">{'9'} <small>{'MIN'}</small></b><span>{b('e.bus')}</span></X></div>
      </div>
      <div className="bd-sec"><h3>{b('e.sky')}</h3>
        <div className="bd-two">
          <X><b className="bd-num">{'07:52'}</b><span>{b('e.sunrise')}</span></X><X><b>{b('e.waning')}</b><span>{b('e.moon')}</span></X>
          <X cls="bd-full bd-dim"><b>{b('e.aurora')}</b><span>{b('e.aurora_sub')}</span></X>
        </div>
      </div>
    </div>
  )
}
