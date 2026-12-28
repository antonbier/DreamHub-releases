// A PIN is 4 to 8 digits. Whatever else arrives in a PIN field (a letter, a
// space, something a password manager filled in) is dropped.
export const digitsOnly = (v: string): string => v.replace(/\D/g, '').slice(0, 8)
