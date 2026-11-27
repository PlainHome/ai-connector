// The link to where the program comes from. The address is data from the program
// (Catalog.origin), the label is a text; it opens in the person's browser like every outside link.
import { useWizard } from '../context.ts'
import LinkOut from './LinkOut.tsx'

export default function OriginLink() {
  const { catalog } = useWizard()
  if (!catalog.origin) return null
  return <LinkOut href={catalog.origin} titleKey="ui.origin.link" />
}
