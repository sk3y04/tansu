// Package webapi hosts the self-hosted web transport: the chi router, auth,
// SSE hub, contract DTOs and the embedded SPA. It is the web module's public
// surface so the cmd/provenance composition root can import it; the module's
// internal-only helpers live under web/internal and stay invisible to cmd.
package webapi
