import { useI18n } from '../../i18n.ts'

/** The words inside a board picture: keys under ui.boards. in the catalogue. */
export function useBoardText() {
  const { t } = useI18n()
  return (key: string) => t(`ui.boards.${key}`)
}
