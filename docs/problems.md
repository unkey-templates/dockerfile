# Problem types

Errors from Pixelbox use `application/problem+json` (RFC 9457). Every body has `type`, `title`, `status`, `detail`, and `instance`. `requestId` repeats the `X-Request-Id` header.

`type` is a URN. Clients can branch on it. It is not a page you fetch.

| Type | Status | When |
| --- | --- | --- |
| `urn:pixelbox:problem:bad-request` | 400 | The body or form could not be read, or a required field is missing. |
| `urn:pixelbox:problem:invalid-image` | 400 | The file is not a PNG, JPEG, GIF, or WebP image we can read, or its dimensions are over the limit. |
| `urn:pixelbox:problem:invalid-option` | 400 | A convert option or QR field failed validation. |
| `urn:pixelbox:problem:unsupported-media` | 415 | The content type is not accepted on that route. |
| `urn:pixelbox:problem:payload-too-large` | 413 | The body is over 10 MB. |
| `urn:pixelbox:problem:not-found` | 404 | No route matches the path. |
| `urn:pixelbox:problem:method-not-allowed` | 405 | The path exists, and this method is not one of its methods. |
| `urn:pixelbox:problem:tool-missing` | 503 | The request needs `cwebp` or `dwebp`, and that binary is not on `PATH`. |
| `urn:pixelbox:problem:internal-error` | 500 | Processing failed after the request was accepted. |

`GET /healthz` is not a problem response. It returns JSON: `status` `ok` and HTTP 200 when both WebP tools are present, or `status` `degraded` and HTTP 503 when one is missing.
