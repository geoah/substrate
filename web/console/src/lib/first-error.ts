/** Shows a person the first field a form refused. A form that scrolls may hold
 * it out of sight, and the press on its button would seem to do nothing. The
 * cursor goes into the field's control, and the whole field, its message
 * included, comes into view. It waits a frame, for the errors the form was
 * just given to be drawn. */
export function showFirstError(form: HTMLElement | null) {
  requestAnimationFrame(() => {
    const control = form?.querySelector<HTMLElement>('[aria-invalid="true"]')
    control?.focus({ preventScroll: true })
    control
      ?.closest('[data-slot="field"]')
      ?.scrollIntoView?.({ block: "nearest" })
  })
}
