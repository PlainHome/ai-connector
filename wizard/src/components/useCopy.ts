// The one place that copies a sentence to the clipboard, for the First prompts page and the boards.
// Without a clipboard in this view the sentence is selected so the person can copy it themselves.
import { useRef, useState } from 'react'

export function useCopy(sentence: string, onTried: () => void) {
  const [state, setState] = useState<'no' | 'copied' | 'select'>('no')
  const textRef = useRef<HTMLSpanElement>(null)
  const copy = async () => {
    onTried()
    try {
      await navigator.clipboard.writeText(sentence)
      setState('copied')
    } catch {
      const node = textRef.current
      if (node) window.getSelection()?.selectAllChildren(node)
      setState('select')
    }
  }
  return { state, textRef, copy }
}
