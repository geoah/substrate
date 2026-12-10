// Stands in for @openuidev/devtools (vite.config.ts aliases it here). In a
// development build @openuidev/react-lang mounts that widget by itself, and
// the widget loads its code from a CDN at run time: a third party learns
// who runs the app, and code nobody reviewed runs beside the owner's token.
export function OpenUIDevtools(): null {
  return null
}
