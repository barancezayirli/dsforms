/**
 * What each page of the list had before the new look, taken from the running app of 21 December 2026 (6a81f8c): the
 * words that belong to the page, and what can be pressed or filled in, by the start of its name. The menu, the search
 * and the notices around a page are not here. A task that restyles a page keeps all of it, or changes a line here and
 * says which line of the design does. `headings` are those over the columns of a table: a phone shows a list, which has
 * none (planning/design/brief.md, "On a phone"). `notOnAPhone` are the controls that a picture leaves out there, and
 * that have another way; `onlyOnAPhone` are those that a wider screen has no use for.
 */
export const today: Record<string, { words: string[]; controls: string[]; headings?: string[]; notOnAPhone?: string[]; onlyOnAPhone?: string[] }> = {
  'sign in': { words: [], controls: ['Username', 'Password', 'Log in'] },
  'sign in, refused': { words: ['Invalid username or password.'], controls: ['Username', 'Password', 'Log in'] },
  'sign in, after a sign-out that did not finish': { words: ['could not be ended on the server', 'change your password'], controls: ['Username', 'Password', 'Log in'] },
  'sign in, after a password change': { words: ['Your password was changed. Sign in with the new one.'], controls: ['Username', 'Password', 'Log in'] }, // F2-R3, new since
  'thank you': { words: ['came through'], controls: [] },
  'not found': { words: [], controls: ['Back to'] },

  'home, new install': {
    // The greeting and three steps, and no zeros (lead, 2026-12-21). A form without a message has the rest: overview_test.go.
    words: ['Good ', 'Create a form', 'Put it on your site', 'Send a test'],
    controls: ['New form', 'Create a form'],
  },
  'forms, none': { words: ['No forms yet', 'A form is a name, a notify address and an endpoint.'], controls: ['New form', 'Create your first form'] },
  'waitlists, none': { words: ['No waitlists yet', 'hands out positions from #1'], controls: ['New waitlist', 'Create a waitlist'] },
  'quarantine, nothing held': { words: ['Auto-deleted after 30 days', 'threshold 6', 'Quarantine is clear', 'Nothing has crossed the threshold.'], controls: ['Tune filter', 'Tune the filter'] },
  'rules, none': {
    words: ['Allow always beats block.', 'Blocklist', '0 rules', 'No block rules yet.', 'Custom keywords', 'Each hit scores +5', 'Score threshold', 'Lenient · 9', 'Balanced · 6', 'Strict · 4', 'Allowlist'],
    controls: ['Email', 'Domain', 'IP', 'CIDR', 'Rule to block', 'Block', 'Keyword to add', 'Add', 'Address to allow', 'Why this address is allowed', 'Allow'],
  },
  'tokens, none': { words: ['Credentials for MCP clients.', 'No tokens yet', 'Connected apps', 'No apps connected', '/mcp without a token'], controls: ['New token'] },
  'search, no words': { words: ['Search submissions', 'Matches are across every field of every accepted submission.'], controls: [] },
  'new form': { words: ['A name and a notify address is all it needs.', 'Leave empty to store submissions without emailing anyone.', '_redirect'], controls: ['Name', 'Notify address', 'Redirect after submit', 'Webhook URL', 'Webhook format', 'Create form', 'Cancel'] },
  'new waitlist': { words: ['Variables: {{email}} {{name}} {{position}}', '_redirect'], controls: ['Name', 'Redirect after signup', 'Confirmation subject', 'Confirmation body', 'Create waitlist', 'Cancel'] },
  'new user': { words: ['Add user', 'minimum 12 characters'], controls: ['Username', 'Password', 'Confirm password', 'Add user', 'Cancel'] },
  'new token': {
    words: ['A credential for one MCP client.', 'Give a client only what it needs.', 'Nothing undoes this.', 'All forms', 'Only the forms I choose'],
    controls: ['Name', 'read', 'write', 'delete', 'All forms', 'Only the forms I choose', 'Create token', 'Cancel'],
  },
  account: { words: ['Signed in as admin', 'This signs out every session on every device, including this one.', 'minimum 12 characters'], controls: ['Current password', 'New password', 'Confirm new password', 'Update password'] },
  backups: {
    words: ['Everything lives in one SQLite file.', 'healthy', 'size', 'unread', 'journal', 'API tokens and login sessions are left out.', 'It cannot be undone.', 'everyone is signed out', 'Drop a .db file, or browse', 'up to 100 MB'],
    controls: ['Download snapshot', 'file', 'Restore database'],
  },
  'consent, app not registered': { words: ['This client is not registered with this Formward.', 'Start the connection again from the client.'], controls: [] },

  home: {
    words: ['forms on this instance', 'held in quarantine', 'Submissions', 'Unread', 'Spam held', 'Waitlist', 'Submissions over time', 'Top spam signals', 'Link markup',
      'Rate limit', 'By form', 'Recent', 'A visitor', 'Please call me about order'],
    controls: ['New form', '7d', '30d', '90d', 'Contact', 'Quiet', 'A A visitor'],
    headings: ['Received', 'Held', 'Read rate'],
  },
  forms: { words: ['submission', 'no notification address', 'total', 'unread', 'held', 'Contact', 'Quiet'], controls: ['New form', 'Form settings', 'Contact', 'Quiet', 'Submissions'] },
  form: {
    words: ['/f/', 'Total', 'Unread', 'Held', 'A visitor', 'visitor-', 'Please call me about order', 'new', '1–1 of 1'],
    controls: ['Export CSV', 'Settings', 'Mark all read', 'review them', 'Select this submission', 'A visitor', 'Delete submission', 'Rows'],
    headings: ['From', 'Preview', 'Signals', 'Received'],
    notOnAPhone: ['Delete submission'], // batch-1/messages-phone.png: by ticking, or where the message is read
  },
  'form, no messages': { words: ['/f/', 'inbox zero', 'nothing quarantined', 'No submissions yet'], controls: ['Export CSV', 'Settings', 'Mark all read', 'Get the snippet'] },
  'form settings': {
    words: ['/f/', 'Leave empty to store submissions without emailing anyone.', 'Spam & abuse', 'one markup link holds', 'Endpoint', '_honeypot', 'Danger zone'],
    controls: ['Submissions', 'Name', 'Notify address', 'Redirect after submit', 'Webhook URL', 'Webhook format', 'Quarantine', 'Instance default', 'Lenient · 9', 'Balanced · 6', 'Strict · 4',
      'Save changes', 'Cancel', 'Copy', 'Copy snippet', 'Export CSV', 'Delete form'],
  },
  message: {
    words: ['1 of 1', 'A visitor', 'visitor-', '2001:db8::', 'email', 'name', 'message', 'Please call me about order', 'Spam check passed', 'score'],
    controls: ['Contact', 'Delete submission', 'Reply'],
  },
  search: { words: ['1 result for', 'A visitor', 'Contact', 'Please call me about order'], controls: ['A A visitor'] },
  'search, nothing found': { words: ['0 results for zzqxnothing', 'Nothing matched', 'Held submissions are not searched'], controls: ['Check quarantine'] },
  quarantine: {
    words: ['threshold 6', 'A seller', '2001:db8::', 'why it was held', 'score 6 / 6', 'Link markup', 'field message', 'Restoring moves this submission back'],
    controls: ['Tune filter', 'Empty quarantine', 'Select this submission from A seller', 'A seller', 'Not spam', 'Delete', 'Block this IP address', 'Block this sender', 'Always allow this sender', 'Report a mistake', 'Rows'],
    headings: ['From', 'Signals', 'Score'],
    onlyOnAPhone: ['Back to the list'], // GRD-AC45: a wide screen has the list beside it
    notOnAPhone: ['Select', 'A seller', 'Not spam', 'Delete', 'Rows'], // T11 U7: the list is behind "Back to the list"
  },
  // The same page with no message chosen: a phone shows the list alone (T11 U7).
  'quarantine, the list': {
    words: ['Auto-deleted after 30 days', 'threshold 6', 'Awaiting review', 'Retention', 'A seller', '2001:db8::', 'Link markup'],
    controls: ['Tune filter', 'Empty quarantine', 'Select this submission from A seller', 'A seller', 'Not spam', 'Delete', 'Rows'],
    headings: ['From', 'Signals', 'Score'],
    onlyOnAPhone: ['Back to the list'],
    notOnAPhone: ['Back to the list', 'Not spam', 'Delete', 'Block this', 'Always allow', 'Report a mistake'],
  },
  rules: {
    words: ['Blocklist', 'Custom keywords', 'Score threshold', 'Allowlist'],
    controls: ['Email', 'Domain', 'IP', 'CIDR', 'Rule to block', 'Block', 'Remove rule', 'Keyword to add', 'Add', 'Address to allow', 'Why this address is allowed', 'Allow'],
    headings: ['Rule', 'Type', 'Blocked', 'Added'],
  },
  waitlists: { words: ['Email-keyed signup lists', 'open', '/w/', '1 signups', '0 signups', 'Launch', 'Later'], controls: ['New waitlist', 'Launch', 'Signups', 'Waitlist settings', 'Later'] },
  waitlist: { words: ['/w/', 'Signups', 'deduplicated by email', '#1', 'signup-'], controls: ['Export CSV', 'Broadcast', 'Settings', 'Remove signup'], headings: ['Email', 'Joined'] },
  'waitlist, no signups': { words: ['/w/', 'No signups yet'], controls: ['Export CSV', 'Broadcast', 'Settings', 'Get the snippet'] },
  'waitlist settings': {
    words: ['/w/', 'Variables: {{email}} {{name}} {{position}}', 'Endpoint', '_honeypot', 'Danger zone', 'deletes every signup on it'],
    controls: ['Name', 'Redirect after signup', 'Confirmation subject', 'Confirmation body', 'Save changes', 'Cancel', 'Copy snippet', 'Delete waitlist'],
  },
  'new email to a waitlist': { words: ['New broadcast', 'closing this page does not stop it', 'recipient', 'Recent sends', 'News', '0/1'], controls: ['Back', 'Subject', 'Body', 'Send broadcast', 'News'] },
  'email to a waitlist': { words: ['News', 'Sent', 'Pending', 'Failed', 'Recipients', 'subject', 'body', 'We open soon.'], controls: ['Back'] },
  users: { words: ['Everyone who can sign in to this instance.', 'admin', 'you', 'Cannot remove yourself', 'person-', 'signs out every session on every device'], controls: ['Add user', 'Remove', 'Change password'], headings: ['User', 'Added'] },
  tokens: { words: ['Script', 'read', 'All forms', 'Never', 'Connected apps'], controls: ['New token', 'Revoke'], headings: ['Name', 'Scopes', 'Reach', 'Last used', 'Expires'] },
  consent: {
    words: ['Connect Assistant', 'It will act on your Formward as admin', 'sign-in results go to 127.0.0.1:9', 'http://127.0.0.1:9/callback', 'Give a client only what it needs.', 'You can disconnect it any time'],
    controls: ['read', 'write', 'delete', 'All forms', 'Only the forms I choose', 'Quiet', 'Contact', 'Allow', 'Deny'],
  },
};
