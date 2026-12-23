/** The marks around a typed name that keep its direction to itself, where no element can. */
export const withoutMarks = (text: string) => text.replace(/[\u2068\u2069]/g, '');

/** Exactly these words of ours with a typed name in them, which may have those marks around it. */
export function naming(before: string, name: string, after = ''): RegExp {
  const plain = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return new RegExp(`^${plain(before)}\\u2068?${plain(name)}\\u2069?${plain(after)}$`);
}
