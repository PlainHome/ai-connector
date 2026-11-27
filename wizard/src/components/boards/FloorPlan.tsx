// Board 3, Floor plan: the house from above, drawn with walls, doors, windows and furniture.
// Rooms glow when their lights are on. Made-up data.
import { useId } from 'react'
import { useBoardText } from './useBoardText.ts'

export default function FloorPlan() {
  const b = useBoardText()
  // Ids are per instance: the board is on the page and, opened large, in the dialog at the same time.
  const uid = useId().replace(/\W/g, '')
  const id = (n: string) => `bd-${n}-${uid}`
  return (
    <div className="bd-board bd-gC">
      <div className="bd-side">
        <div className="bd-clock bd-num">{'18:33'}</div>
        <div className="bd-m">{b('c.date')}</div>
        <div className="bd-nav"><span className="bd-on">{b('c.nav1')}</span><span>{b('c.nav2')}</span><span>{b('c.nav3')}</span><span>{b('c.nav4')}</span></div>
        <div className="bd-facts"><div>{b('c.temps')}</div><div className="bd-m">{b('c.pollen')}</div></div>
      </div>
      <svg viewBox="0 0 720 456">
        <defs>
          <radialGradient id={id('warm')} cx="45%" cy="50%" r="65%"><stop offset="0" stopColor="#ffd27a" stopOpacity=".55" /><stop offset="1" stopColor="#ffd27a" stopOpacity="0" /></radialGradient>
          <radialGradient id={id('pink')} cx="60%" cy="50%" r="65%"><stop offset="0" stopColor="#ff7fb5" stopOpacity=".5" /><stop offset="1" stopColor="#ff7fb5" stopOpacity="0" /></radialGradient>
          <pattern id={id('tile')} width="14" height="14" patternUnits="userSpaceOnUse"><path d="M14 0H0V14" fill="none" stroke="#2c333d" strokeWidth="1" /></pattern>
          <pattern id={id('wood')} width="26" height="8" patternUnits="userSpaceOnUse"><path d="M0 8H26" stroke="#262c35" strokeWidth="1" /></pattern>
        </defs>
        {/* floors */}
        <rect x="24" y="24" width="672" height="392" fill="#1d2229" />
        <rect x="24" y="24" width="324" height="244" fill={`url(#${id('wood')})`} /><rect x="252" y="272" width="444" height="144" fill={`url(#${id('wood')})`} /><rect x="24" y="272" width="226" height="144" fill={`url(#${id('wood')})`} />
        <rect x="352" y="24" width="166" height="124" fill={`url(#${id('tile')})`} /><rect x="522" y="24" width="174" height="124" fill={`url(#${id('tile')})`} />
        {/* light */}
        <rect x="24" y="24" width="324" height="244" fill={`url(#${id('warm')})`} /><rect x="252" y="272" width="444" height="144" fill={`url(#${id('pink')})`} />
        {/* furniture */}
        <g fill="#333b47" stroke="#4a5462" strokeWidth="1.5">
          <rect x="44" y="150" width="200" height="96" rx="6" fill="#2a313b" stroke="none" />
          <path d="M52 70h150v40h-104v70h-46z" /><path d="M58 76h138v10h-138zM58 76h10v98h-10z" fill="#3d4654" stroke="none" />
          <rect x="122" y="128" width="70" height="38" rx="4" />
          <rect x="36" y="196" width="14" height="60" rx="2" /><rect x="290" y="36" width="46" height="46" rx="23" fill="#2f5d47" stroke="#3f7a5d" />
          <rect x="262" y="150" width="64" height="100" rx="6" /><circle cx="250" cy="170" r="9" /><circle cx="250" cy="230" r="9" /><circle cx="338" cy="170" r="9" /><circle cx="338" cy="230" r="9" />
          <path d="M360 32h150v26h-124v82h-26z" /><circle cx="372" cy="92" r="7" /><circle cx="372" cy="116" r="7" /><rect x="430" y="36" width="34" height="18" rx="3" fill="#252b34" />
          <rect x="610" y="34" width="78" height="40" rx="14" fill="#2b323c" /><rect x="618" y="40" width="62" height="28" rx="10" fill="#222830" stroke="none" />
          <rect x="530" y="34" width="34" height="26" rx="4" /><circle cx="547" cy="47" r="7" fill="#222830" />
          <rect x="532" y="104" width="24" height="34" rx="10" /><rect x="532" y="96" width="24" height="10" rx="2" />
          <rect x="360" y="232" width="110" height="26" rx="3" /><rect x="600" y="160" width="88" height="20" rx="3" />
          <rect x="560" y="296" width="124" height="104" rx="6" /><rect x="566" y="302" width="50" height="30" rx="6" fill="#465061" /><rect x="566" y="364" width="50" height="30" rx="6" fill="#465061" /><path d="M622 300v96" />
          <rect x="652" y="282" width="34" height="12" rx="2" /><rect x="652" y="402" width="34" height="10" rx="2" />
          <rect x="262" y="282" width="120" height="22" rx="3" /><rect x="262" y="340" width="70" height="60" rx="30" fill="#2a313b" />
          <rect x="36" y="284" width="120" height="44" rx="3" /><circle cx="96" cy="350" r="14" /><rect x="70" y="290" width="44" height="26" rx="2" fill="#222830" />
          <rect x="184" y="284" width="54" height="120" rx="3" /><path d="M184 314h54M184 344h54M184 374h54" />
          <rect x="36" y="384" width="26" height="26" rx="13" fill="#2f5d47" stroke="#3f7a5d" />
        </g>
        {/* walls */}
        <g fill="none" stroke="#56606f" strokeWidth="8" strokeLinecap="square">
          <rect x="20" y="20" width="680" height="400" />
          <path d="M350 20V110M350 150V190M350 240V270" /><path d="M520 20V150" /><path d="M350 150H410M460 150H560M610 150H700" />
          <path d="M20 270H130M180 270H350" /><path d="M350 270H420M470 270H700" /><path d="M250 270V420" />
        </g>
        {/* doors */}
        <g fill="none" stroke="#7b8696" strokeWidth="1.5">
          <path d="M350 110v40M350 110a40 40 0 0 1 40 40" /><path d="M350 190v50M350 240a50 50 0 0 0 -50 -50" />
          <path d="M410 150h50M410 150a50 50 0 0 0 50 -50" /><path d="M560 150h50M610 150a50 50 0 0 0 -50 -50" />
          <path d="M130 270h50M130 270a50 50 0 0 0 50 50" /><path d="M420 270h50M470 270a50 50 0 0 1 -50 50" />
        </g>
        {/* windows */}
        <g stroke="#57e0d0" strokeWidth="4" strokeLinecap="round"><path d="M70 20H190M400 20H480M560 20H600M20 90V190M60 420H170" /></g>
        <path d="M520 420H640" stroke="#ffc15e" strokeWidth="5" strokeLinecap="round" /><path d="M520 420l60 22" stroke="#ffc15e" strokeWidth="2" />
        {/* front door */}
        <path d="M700 190v50" stroke="#14171c" strokeWidth="9" /><path d="M700 190v50M700 190a50 50 0 0 0 -50 50" fill="none" stroke="#7fd3a0" strokeWidth="2" />
        {/* labels */}
        <g fill="#e6eaf1" fontSize="14" fontWeight="600">
          <text x="212" y="52">{b('room.living')}</text><text x="440" y="96">{b('room.kitchen')}</text><text x="574" y="96">{b('c.bath')}</text>
          <text x="490" y="214">{b('c.hall')}</text><text x="96" y="372">{b('room.office')}</text><text x="400" y="330">{b('room.bedroom')}</text>
        </g>
        <g fill="#aeb6c4" fontSize="12">
          <text x="212" y="70">{b('c.l_living')}</text><text x="440" y="114">{'20,8°'}</text><text x="574" y="114">{b('c.l_bath')}</text>
          <text x="96" y="390">{'20,1°'}</text><text x="400" y="348">{b('c.l_bedroom')}</text>
        </g>
        <circle cx="432" cy="206" r="13" fill="#14171c" stroke="#57e0d0" strokeWidth="3" /><circle cx="432" cy="206" r="4" fill="#57e0d0" /><path d="M370 206h44" stroke="#57e0d0" strokeWidth="2" strokeDasharray="3 5" />
        <text x="452" y="232" fill="#57e0d0" fontSize="12">{b('c.vacuum')}</text>
        <text x="520" y="408" fill="#ffc15e" fontSize="12">{b('c.window')}</text>
        <text x="628" y="226" fill="#7fd3a0" fontSize="12">{b('c.locked')}</text>
      </svg>
    </div>
  )
}
