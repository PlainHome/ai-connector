// Board 1, Graphite: soft dark tiles, one card per room, heating bars. Made-up numbers.
import { useBoardText } from './useBoardText.ts'

const DAYS: [string, string, number, number, string][] = [
  ['fri', '-8°', 6, 28, '-3°'],
  ['sat', '-5°', 24, 30, '0°'],
  ['sun', '-6°', 18, 46, '2°'],
  ['mon', '1°', 60, 30, '5°'],
  ['tue', '0°', 54, 38, '6°'],
]
const BARS: [number, number][] = [[52, 38], [56, 34], [58, 32], [54, 36], [40, 50], [34, 56], [50, 40], [60, 30], [48, 42], [26, 64], [14, 76], [30, 60], [50, 40]]

export default function Graphite() {
  const b = useBoardText()
  return (
    <div className="bd-board bd-gA">
      <div className="bd-col">
        <div className="bd-c">
          <div className="bd-m">{b('a.now')}</div>
          <div className="bd-time bd-num">{'20:14'}</div>
          <div className="bd-m">{b('a.date')}</div>
          {DAYS.map(([d, lo, left, w, hi]) => (
            <div key={d} className="bd-fr bd-num">
              <span>{b(`day.${d}`)}</span>
              <span>{lo}</span>
              <div className="bd-trk"><i style={{ left: `${left}%`, width: `${w}%` }} /></div>
              <span>{hi}</span>
            </div>
          ))}
        </div>
        <div className="bd-c">
          <div className="bd-m">{b('a.power')}</div>
          <svg viewBox="0 0 200 112">
            <path d="M20 100 A80 80 0 0 1 72 26" fill="none" stroke="#7fd3a0" strokeWidth="16" strokeLinecap="round" />
            <path d="M82 22 A80 80 0 0 1 138 30" fill="none" stroke="#f2b25c" strokeWidth="16" />
            <path d="M148 36 A80 80 0 0 1 180 100" fill="none" stroke="#ef7b5d" strokeWidth="16" strokeLinecap="round" />
            <path d="M100 100 L46 60" stroke="#f1f2f5" strokeWidth="4" strokeLinecap="round" fill="none" />
            <circle cx="100" cy="100" r="6" fill="#f1f2f5" />
          </svg>
          <div className="bd-time bd-num" style={{ fontSize: '1.8rem', textAlign: 'center' }}>{'1,1 kW'}</div>
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginTop: 12 }}>
            <span className="bd-chip">{b('a.car')}</span>
            <span className="bd-chip">{b('a.water')}</span>
          </div>
        </div>
      </div>
      <div className="bd-rooms">
        <Room name="loft" temp="18,5°" sub="a.sub_loft" heat={60} color="var(--warm)" />
        <Room name="kitchen" temp="20,0°" sub="a.sub_kitchen" heat={0} />
        <Room name="living" temp="19,0°" sub="a.sub_living" heat={80} color="var(--warm)" wide />
        <Room name="bedroom" temp="20,0°" sub="a.sub_bedroom" heat={48} color="var(--hot)" />
        <Room name="garden" temp="8,0°" sub="a.frost" heat={0} cool />
        <Room name="garage" temp="4,5°" sub="a.frost" heat={0} cool />
        <Room name="outside" temp="-8,0°" sub="a.sub_outside" heat={0} />
      </div>
      <div className="bd-col">
        <div className="bd-c">
          <div className="bd-m">{b('a.source')}</div>
          <svg viewBox="0 0 240 200">
            <path d="M120 44 V100 H190" fill="none" stroke="#f2b25c" strokeWidth="2.5" />
            <path d="M50 100 H190" fill="none" stroke="#6fb3ea" strokeWidth="2.5" />
            <path d="M120 156 V100" fill="none" stroke="#ef7b9c" strokeWidth="2.5" />
            <g fill="#24272e" strokeWidth="3">
              <circle cx="120" cy="30" r="26" stroke="#f2b25c" />
              <circle cx="36" cy="100" r="26" stroke="#6fb3ea" />
              <circle cx="204" cy="100" r="26" stroke="#7fd3a0" />
              <circle cx="120" cy="170" r="26" stroke="#ef7b9c" />
            </g>
            <g fill="#f1f2f5" fontSize="11" textAnchor="middle">
              <text x="120" y="27">{b('a.solar')}</text><text x="120" y="41" fontWeight="700">{'6,2'}</text>
              <text x="36" y="97">{b('a.grid')}</text><text x="36" y="111" fontWeight="700">{'14,1'}</text>
              <text x="204" y="97">{b('a.home')}</text><text x="204" y="111" fontWeight="700">{'23,7'}</text>
              <text x="120" y="167">{b('a.battery')}</text><text x="120" y="181" fontWeight="700">{'3,4'}</text>
            </g>
          </svg>
          <div className="bd-m" style={{ textAlign: 'center' }}>{b('a.kwh')}</div>
        </div>
        <div className="bd-c">
          <div className="bd-m">{b('a.hour')}</div>
          <svg viewBox="0 0 240 90">
            <g fill="#6f7dc0">{BARS.map(([y, h], i) => <rect key={i} x={6 + i * 18} y={y} width="12" height={h} />)}</g>
            <g fill="#7fd3a0"><rect x="78" y="40" width="12" height="12" /><rect x="96" y="34" width="12" height="16" /><rect x="168" y="26" width="12" height="14" /><rect x="186" y="14" width="12" height="20" /></g>
          </svg>
          <div className="bd-m" style={{ display: 'flex', justifyContent: 'space-between' }}><span>{'00'}</span><span>{'08'}</span><span>{'16'}</span><span>{'24'}</span></div>
        </div>
      </div>
    </div>
  )
}

function Room({ name, temp, sub, heat, color, wide, cool }: { name: string; temp: string; sub: string; heat: number; color?: string; wide?: boolean; cool?: boolean }) {
  const b = useBoardText()
  return (
    <div className={wide ? 'bd-room bd-wide' : 'bd-room'}>
      <div className="bd-in">
        <div>
          <div className="bd-m">{b(`room.${name}`)}</div>
          <b className="bd-num">{temp}</b>
        </div>
        <div className="bd-m" style={cool ? { color: 'var(--cool)' } : undefined}>{b(sub)}</div>
      </div>
      <div className="bd-heat"><i style={{ width: `${heat}%`, background: color }} /></div>
    </div>
  )
}
