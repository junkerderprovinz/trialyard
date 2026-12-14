// The pictures of the cards that hold nothing yet, drawn in GlimStone's house
// style for the picture slot of its empty state.
import log from './art/empty-log.svg?raw'
import previews from './art/empty-previews.svg?raw'

const ART = { log, previews }

export type EmptyKind = keyof typeof ART

export function EmptyArt({ kind }: { kind: EmptyKind }) {
  return <span className="glim-empty-art" dangerouslySetInnerHTML={{ __html: ART[kind] }} />
}
