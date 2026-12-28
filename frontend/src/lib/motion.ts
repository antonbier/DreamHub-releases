// A script's smooth scroll is not covered by the reduced-motion rule in
// style.css (that only shortens CSS animations and transitions), so a person
// who asked their system for less motion gets the jump instead of the glide.
export function scrollBehavior(): ScrollBehavior {
  return window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth'
}
