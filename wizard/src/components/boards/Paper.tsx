// Board 4, Paper: light and calm, a weather station with a small graph for every reading.
// Made-up data.
import { useBoardText } from './useBoardText.ts'

const HOURS: [string, string][] = [['22', '18°'], ['00', '17°'], ['02', '16°'], ['04', '15°'], ['06', '15°'], ['08', '17°']]
const DAYS: [string, string, number, number, string][] = [
  ['thu', '12°', 8, 86, '28°'],
  ['fri', '15°', 24, 36, '20°'],
  ['sat', '13°', 14, 50, '21°'],
  ['sun', '14°', 18, 46, '21°'],
  ['mon', '12°', 8, 30, '17°'],
]
const SPARKS: { key: string; value: string; unit?: string; fill: string; stroke: string; area: string; line: string; sw?: number }[] = [
  { key: 'temp', value: '19,4', unit: '°C', fill: '#ffd9a8', stroke: '#e08a00', area: 'M0 40 C30 42 50 38 70 22 S110 8 130 12 170 30 200 34 V50 H0Z', line: 'M0 40 C30 42 50 38 70 22 S110 8 130 12 170 30 200 34' },
  { key: 'humidity', value: '60', unit: '%', fill: '#cfe3ff', stroke: '#1f6feb', area: 'M0 20 C30 16 50 12 70 26 S110 42 130 40 170 28 200 22 V50 H0Z', line: 'M0 20 C30 16 50 12 70 26 S110 42 130 40 170 28 200 22' },
  { key: 'pressure', value: '1017', fill: '#dfe7f3', stroke: '#5d6b86', area: 'M0 30 C40 28 80 24 120 26 S170 30 200 28 V50 H0Z', line: 'M0 30 C40 28 80 24 120 26 S170 30 200 28' },
  { key: 'wind', value: '3,1', fill: '#e4dcff', stroke: '#7a5cff', sw: 1.6, area: 'M0 44 L20 40 30 44 44 30 52 42 66 20 74 38 90 12 100 34 118 24 130 40 150 30 164 42 180 36 200 42 V50 H0Z', line: 'M0 44 L20 40 30 44 44 30 52 42 66 20 74 38 90 12 100 34 118 24 130 40 150 30 164 42 180 36 200 42' },
  { key: 'rain', value: '0,0', fill: 'none', stroke: '#1f6feb', area: '', line: 'M0 46 H200' },
  { key: 'uv', value: '0', fill: '#ffe8b3', stroke: '#e08a00', area: 'M0 46 H60 C90 46 100 10 120 10 S150 46 170 46 H200 V50 H0Z', line: 'M0 46 H60 C90 46 100 10 120 10 S150 46 170 46 H200' },
]

export default function Paper() {
  const b = useBoardText()
  return (
    <div className="bd-board bd-gD">
      <div className="bd-c">
        <div className="bd-m">{b('d.now')}</div>
        <div className="bd-big bd-num">{'19°'}</div>
        <div className="bd-hrs bd-num">
          {HOURS.map(([h, t]) => <div key={h}><span className="bd-m">{h}</span><b>{t}</b></div>)}
        </div>
        {DAYS.map(([d, lo, left, w, hi]) => (
          <div key={d} className="bd-day bd-num">
            <span>{b(`day.${d}`)}</span><span>{lo}</span>
            <div className="bd-rng"><i style={{ left: `${left}%`, width: `${w}%` }} /></div>
            <span>{hi}</span>
          </div>
        ))}
        <div className="bd-m" style={{ marginTop: 12 }}>{b('d.air')}</div>
      </div>
      <div className="bd-grid">
        {SPARKS.map((s) => (
          <div key={s.key} className="bd-c">
            <div className="bd-k">{b(`d.${s.key}`)}</div>
            <div className="bd-v bd-num">{s.value} <small>{s.unit ?? b(`d.${s.key}_unit`)}</small></div>
            <svg className="bd-spark" viewBox="0 0 200 50" preserveAspectRatio="none">
              {s.area && <path d={s.area} fill={s.fill} />}
              <path d={s.line} fill="none" stroke={s.stroke} strokeWidth={s.sw ?? 2} />
            </svg>
          </div>
        ))}
      </div>
    </div>
  )
}
