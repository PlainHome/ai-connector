// Picks the component for the current step.
import type { StepId } from '../api/types.ts'
import Access from './Access.tsx'
import Assistants from './Assistants.tsx'
import Backup from './Backup.tsx'
import Backups from './Backups.tsx'
import Check from './Check.tsx'
import Connect from './Connect.tsx'
import Done from './Done.tsx'
import Find from './Find.tsx'
import Install from './Install.tsx'
import SignIn from './SignIn.tsx'
import UnknownStep from './UnknownStep.tsx'
import Welcome from './Welcome.tsx'

export default function StepView({ step, signinFailed, lastKnown }: { step: StepId; signinFailed: boolean; lastKnown: StepId }) {
  switch (step) {
    case 'welcome': return <Welcome />
    case 'install': return <Install />
    case 'find': return <Find />
    case 'signin': return <SignIn failed={signinFailed} />
    case 'check': return <Check />
    case 'backup': return <Backup />
    case 'assistants': return <Assistants />
    case 'access': return <Access />
    case 'connect': return <Connect />
    case 'backups': return <Backups />
    case 'done': return <Done />
    default: return <UnknownStep back={lastKnown} />
  }
}
