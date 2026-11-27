// Limits of the emergency kit proof.
/** The server refuses a request body over 64 KB. A real kit file is a few hundred bytes
 *  (the one measured on Home Assistant 2026.11.2 was 384 bytes). */
export const KIT_MAX_BYTES = 64 * 1024

/** The size of the JSON body the proof would be sent as, in bytes (escaping makes text grow). */
export const proofBodyBytes = (text: string): number => new TextEncoder().encode(JSON.stringify({ file: text })).length

