// Board 2, Sunset: big tap tiles on a bright gradient. White means on. Made-up data.
import { useBoardText } from './useBoardText.ts'

type Tile = { letter: string; name: string; sub: string; on?: boolean; dot?: string }

function Tiles({ tiles }: { tiles: Tile[] }) {
  const b = useBoardText()
  return (
    <div className="bd-tiles">
      {tiles.map((x) => (
        <div key={x.name} className={x.on ? 'bd-tile bd-on' : 'bd-tile'}>
          <div className="bd-dot" style={x.dot ? { background: x.dot } : undefined}>{x.letter}</div>
          <div><b>{b(`b.${x.name}`)}</b><span>{x.sub.startsWith('b.') ? b(x.sub) : x.sub}</span></div>
        </div>
      ))}
    </div>
  )
}

export default function Sunset() {
  const b = useBoardText()
  const off = 'b.off'
  return (
    <div className="bd-board bd-gB">
      <div className="bd-side">
        <div className="bd-clock bd-num">{'13:07'}</div>
        <div className="bd-soft">{b('b.date')}<br />{b('b.week')}</div>
        <div><b>{b('b.hello')}</b></div>
        <div className="bd-soft">{b('b.weather')}</div>
        <div className="bd-sep" />
        <div className="bd-soft">{b('b.laundry')}</div>
        <div className="bd-soft">{b('b.garbage')}</div>
        <div className="bd-sep" />
        <svg viewBox="0 0 220 60">
          <path d="M0 48 C20 20 30 50 50 40 S80 10 100 30 130 52 150 44 190 26 220 34 V60 H0Z" fill="#ffffff35" />
          <path d="M0 48 C20 20 30 50 50 40 S80 10 100 30 130 52 150 44 190 26 220 34" fill="none" stroke="#fff" strokeWidth="2" />
        </svg>
        <div className="bd-soft">{b('b.power')}</div>
      </div>
      <div className="bd-secs">
        <div>
          <h3>{b('room.living')}</h3>
          <Tiles tiles={[
            { letter: 'L', name: 'floor', sub: '100 %', on: true },
            { letter: 'C', name: 'ceiling', sub: off },
            { letter: 'W', name: 'window', sub: off },
            { letter: 'TV', name: 'tv', sub: off },
          ]} />
        </div>
        <div>
          <h3>{b('room.kitchen')}</h3>
          <Tiles tiles={[
            { letter: 'K', name: 'worktop', sub: '56 %', on: true },
            { letter: 'D', name: 'dining', sub: off },
            { letter: 'C', name: 'coffee', sub: 'b.ready', on: true },
            { letter: 'F', name: 'fan', sub: off },
          ]} />
        </div>
        <div>
          <h3>{b('b.playing')}</h3>
          <div className="bd-tiles">
            <div className="bd-now">
              <div><b style={{ fontSize: '1.2rem' }}>{b('b.song')}</b><br /><span className="bd-soft">{b('b.speaker')}</span></div>
              <div className="bd-dot" style={{ background: '#fff', color: '#2a1b3d' }}>{'▶'}</div>
            </div>
          </div>
        </div>
        <div>
          <h3>{b('b.homeh')}</h3>
          <Tiles tiles={[
            { letter: 'A', name: 'anna', sub: 'b.home', on: true, dot: '#59c98b' },
            { letter: 'J', name: 'jonas', sub: 'b.home', on: true, dot: '#4aa3ff' },
            { letter: '✕', name: 'alloff', sub: 'b.alloff_sub' },
            { letter: '→', name: 'leaving', sub: 'b.leaving_sub' },
          ]} />
        </div>
      </div>
    </div>
  )
}
