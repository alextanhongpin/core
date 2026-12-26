// Package httpcache provides two net/http middlewares that save work on
// repeated reads: [NewETag] answers 304 Not Modified when the client already
// has the response, and [NewCache] keeps responses to public GET requests in a
// [Store] so that the handler does not run again.
package httpcache

// defaultMaxBytes is the default body size limit of both middlewares.
const defaultMaxBytes = 1 << 20
