/**
 * Generates a W3C Trace Context `traceparent` header value:
 *   00-<32-hex-trace-id>-<16-hex-parent-id>-01
 *
 * Works across both Next.js Server Components (Node/Edge) and Browser runtime
 * using Web Crypto so every storefront request initiates an end-to-end trace
 * from Next.js -> Go Gateway -> gRPC -> Kafka Outbox -> Consumer.
 */
function randomHex(byteLength: number): string {
  const bytes = new Uint8Array(byteLength)
  globalThis.crypto.getRandomValues(bytes)
  // W3C Trace Context forbids all-zero trace-id or span-id.
  if (bytes.every((b) => b === 0)) {
    bytes[bytes.length - 1] = 1
  }
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

export function createTraceparent(): string {
  const traceId = randomHex(16)
  const spanId = randomHex(8)
  return `00-${traceId}-${spanId}-01`
}
