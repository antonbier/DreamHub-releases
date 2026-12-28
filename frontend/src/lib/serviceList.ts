// Shared by the finder (lib/finder.ts) and the bouquet editor.

/** The provider filter's value for the services that have none. */
export const NO_PROVIDER = '\u0000none'

/** The identity a bouquet uses to match an entry to a service: the first ten fields of the reference. */
export const serviceKey = (ref: string) => ref.split(':').slice(0, 10).join(':').toUpperCase()
