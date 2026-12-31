import type { Seeded } from './seed.ts';

/** Words of a page, or the words around something that `seed` named. */
type Words = string | ((d: Seeded) => string);

/**
 * What each page of the list had before the new look, taken from the running app of 21 December 2026 (6a81f8c): the
 * words that belong to the page, and what can be pressed or filled in, by the start of its name. The menu, the search
 * and the notices around a page are not here. A task that restyles a page keeps all of it, or changes a line here and
 * says which line of the design does. `headings` are those over the columns of a table: a phone shows a list, which has
 * none (planning/design/brief.md, "On a phone"). `notOnAPhone` are the controls that a picture leaves out there, and
 * that have another way; `onlyOnAPhone` are those that a wider screen has no use for.
 */
export const today: Record<string, { words: Words[]; controls: string[]; headings?: string[]; notOnAPhone?: string[]; onlyOnAPhone?: string[] }> = {
  'sign in': { words: [], controls: ['Username', 'Password', 'Sign in'] },
  'sign in, refused': { words: ['Invalid username or password.'], controls: ['Username', 'Password', 'Sign in'] },
  'sign in, after a sign-out that did not finish': { words: ['could not be ended on the server', 'change your password'], controls: ['Username', 'Password', 'Sign in'] },
  'sign in, after a password change': { words: ['Your password was changed. Sign in with the new one.'], controls: ['Username', 'Password', 'Sign in'] }, // F2-R3, new since
  'thank you': { words: ['came through'], controls: [] },
  'not found': { words: [], controls: ['Back to'] },

  'home, new install': {
    // The greeting and three steps, and no zeros (lead, 2026-12-21). A form without a message has the rest: overview_test.go.
    words: ['Good ', 'Create a form', 'Put it on your site', 'Send a test'],
    controls: ['New form', 'Create a form'],
  },
  'forms, none': { words: ['No forms yet', 'A form is a name, a notify address and an endpoint.'], controls: ['New form', 'Create your first form'] },
  // The waitlists, the settings and letting an app in have the words of the pictures (GRD-D21): design/sketch/gen/b4.py and b5.py.
  'waitlists, none': { words: ['No waitlists yet', 'Each person gets a position'], controls: ['Create a waitlist'] },
  'quarantine, nothing held': { words: ['Auto-deleted after 30 days', 'threshold 6', 'Quarantine is clear', 'Nothing has crossed the threshold.'], controls: ['Tune filter', 'Tune the filter'] },
  'rules, none': {
    words: ['Allow always beats block.', 'Blocklist', '0 rules', 'No block rules yet.', 'Custom keywords', 'Each hit scores +5', 'Score threshold', 'Lenient · 9', 'Balanced · 6', 'Strict · 4', 'Allowlist'],
    controls: ['Email', 'Domain', 'IP', 'CIDR', 'Rule to block', 'Block', 'Keyword to add', 'Add', 'Address to allow', 'Why this address is allowed', 'Allow'],
  },
  'tokens, none': { words: ['What your agents and apps may do here.', 'No agent has access', '/mcp', 'Connected apps', 'No apps connected'], controls: ['New token'] },
  skills: { words: ['Ready-made jobs for your own agent. They use your access token.', 'Spam that learns', 'Sort by intent', 'Build a form', 'How to add one', 'Give it access', 'Add the skill', 'Ask for it'], controls: ['Copy for Claude', 'Download'] }, // T55 of phase 5, settings.skills.on
  'search, no words': { words: ['Search submissions', 'Matches are across every field of every accepted submission.'], controls: [] },
  // Its landing page and its chat address are chosen once it is there (planning/design/batch-3, form.new).
  'new form': { words: ['A name is all it needs. The rest can wait.', 'Leave it empty to only keep messages here.', 'You get an address to put in it.', 'You paste one line into your site.'], controls: ['Name', 'Send an email to', 'I have my own HTML', 'Give me a ready-made form', 'Create form', 'Cancel'] },
  'new waitlist': { words: ['{{name}}', '{{email}}', '{{position}}', 'Leave the subject empty to send nothing.', '_redirect'], controls: ['Name', 'Page after joining', 'Subject', 'Text', 'Create waitlist', 'Cancel'] },
  'new user': { words: ['Add a user', 'They can do everything you can.', 'At least 12 characters.'], controls: ['User name', 'Password', 'The same password again', 'Add user', 'Cancel'] },
  'new token': {
    words: ['Give it only what it needs.', 'Nothing undoes this.', 'Which forms', 'All forms', 'Only the ones I choose', 'No forms yet, so it will reach every form you create.'],
    controls: ['Name', 'Read', 'Write', 'Delete', 'All forms', 'Only the ones I choose', 'Make the token', 'Cancel'],
  },
  account: { words: ['Signed in as admin', 'A new password signs you out on every other device. This one stays signed in.', 'At least 12 characters.'], controls: ['Current password', 'New password', 'The same password again', 'Save password'] },
  backups: {
    words: ['Your data', 'Size', 'Unread', 'Journal', 'In it 0 forms, 0 messages, 0 waitlists', 'Access tokens and sign-ins are left out.', 'This replaces everything here with the file.', 'Everyone is signed out', 'Drop a .db file here, or choose one', 'Any size, with three times that and 100 MB free on the disk'],
    controls: ['Download a copy', 'file', 'Restore'],
  },
  'consent, app not registered': { words: ['We stopped this', 'not registered', 'Start again from the app.'], controls: [] },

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
    headings: ['From', 'Preview', 'Tags', 'Received'],
    notOnAPhone: ['Delete submission'], // batch-1/messages-phone.png: by ticking, or where the message is read
  },
  'form, no messages': { words: ['/f/', 'inbox zero', 'nothing quarantined', 'No submissions yet'], controls: ['Export CSV', 'Settings', 'Mark all read', 'Get the snippet'] },
  // One page until T38, in sections since (planning/design/batch-3, form.settings, form.connect and form.fields).
  'form settings': { words: ['/f/', 'Leave it empty to only keep messages here.', 'Delete this form'], controls: ['Basics', 'Connect', 'Fields', 'Spam', 'After a submit', 'Freebie', 'Ready-made form', 'Name', 'Send an email to', 'Save changes', 'Export messages', 'Delete form'] },
  'form connect': { words: ['/f/', 'Address', 'Or start from this form', '_honeypot', 'It works', 'Last message', 'In all'], controls: ['Basics', 'Connect', 'Fields', 'Spam', 'After a submit', 'Freebie', 'Ready-made form', 'Copy', 'Copy the form'] },
  'form fields': { words: ['/f/', 'Which fields', 'Every field your form sends is kept.', 'Trap for bots'], controls: ['Basics', 'Connect', 'Fields', 'Spam', 'After a submit', 'Freebie', 'Ready-made form', 'Accept any field', 'Only the fields I choose', 'Name of the trap field', 'Save changes'],
    notOnAPhone: ['Add a field'], onlyOnAPhone: ['Add a field'] }, // hidden, at every width, while any field is accepted
  'form spam': { words: ['/f/', 'How strict', 'Nothing is thrown away.'], controls: ['Basics', 'Connect', 'Fields', 'Spam', 'After a submit', 'Freebie', 'Ready-made form', 'As for every form', 'Lenient · 9', 'Balanced · 6', 'Strict · 4', 'Save changes'] },
  // Three fields until T34 of phase 4, a list since (form.actions and form.action).
  'form after a submit': { words: ['/f/', 'What happens after a submit', 'From top to bottom. If one fails, the next ones still run.', 'A message passes the spam check', 'Nothing else yet. The message waits in the inbox.'],
    controls: ['Basics', 'Connect', 'Fields', 'Spam', 'After a submit', 'Freebie', 'Ready-made form', 'Add an action'] },
  'a new action, its kinds': { words: ['Add an action', 'What should happen after a submit?', 'to you or a colleague', 'one of yours', 'as JSON, to any address', 'where the visitor lands'],
    controls: ['Send an email', 'Post to Slack', 'Post to Discord', 'Add to a waitlist', 'Send to a webhook', 'Show a page'] },
  'a new action, a webhook': { words: ['Send to a webhook', 'We send each message there as JSON.'], controls: ['All actions', 'Address', 'Save action', 'Send a test'] },
  'an action': { words: ['Show a page', "Simple, and it fits your visitor's light or dark setting."], controls: ['All actions', 'Our thank-you page', 'A page of your own', 'Address', 'Save action', 'See our page'] },
  'form freebie': { words: ['/f/', 'Give something back', 'A price list, a guide or a discount page, for whoever fills in the form.'], controls: ['Basics', 'Connect', 'Fields', 'Spam', 'After a submit', 'Freebie', 'Add a freebie'] }, // T41, form.freebie.none
  'who got the freebie': { words: ['Who got it', 'Nobody yet', 'People who fill in the form show here with the time they got it.'], controls: ['Freebie'] }, // T42, form.recipients.none
  'the name before visitors': { words: ['Branding', 'Made with Formward', 'On the thank-you page, the ready-made form and the emails to your visitors.', 'You can close this page.'], controls: ['Branding', 'Usage data', 'Show'] }, // T44, settings.branding.off
  'the usage data': { words: ['Settings', 'Usage data', 'Off unless you turn it on. It helps us see what people use.', 'What is sent, once a week', 'The version of Formward', 'How many forms and messages there are', 'Which features are on', 'Never sent', 'What is in a message', 'Names, email and IP addresses', 'The address of your server', 'We see the internet address it comes from, as with every request, and don’t keep it.'], controls: ['Branding', 'Usage data', 'Send usage data'] }, // T70 of phase 6, settings.analytics.off
  'thanks of a form': { words: ['Thanks, that came through', 'You can close this page.'], controls: [] }, // T41, public.thanks.plain
  'thanks of a form, a key that nobody has': { words: ['Thanks, that came through', 'You can close this page.'], controls: [] },
  'form ready-made': { words: ['/f/', 'Your form', 'The fields come from', 'Put it on your site', 'Paste this where the form should be.', '/embed.js', 'Preview'],
    controls: ['Basics', 'Connect', 'Fields', 'Spam', 'After a submit', 'Ready-made form', 'Title', 'Button', 'Thank-you text', 'Light', 'Dark', 'As the visitor', 'Save changes', 'Copy the code', 'Open it'] },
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
  waitlists: { words: ['2 waitlists · 1 signup', '/w/', 'signups 1', 'signups 0', 'Launch', 'Later'], controls: ['New waitlist', 'Launch', 'Signups', 'Settings', 'Later'] },
  waitlist: { words: ['/w/', 'Signups 1', '#1', 'signup-'], controls: ['Export CSV', 'Write to everyone', 'Settings', 'Remove signup-'], headings: ['Person', 'Position', 'Joined'] },
  'waitlist, no signups': { words: ['/w/', 'Nobody yet', 'people show here from number 1.'], controls: ['Export CSV', 'Write to everyone', 'Settings', 'Get the form'] },
  'waitlist settings': {
    words: ['/w/', '{{name}}', '{{email}}', '{{position}}', 'Put it on your site', '_honeypot', 'Delete this waitlist', 'Its 1 signup'],
    controls: ['Name', 'Page after joining', 'Subject', 'Text', 'Save changes', 'Cancel', 'Copy', 'Signups', 'Delete waitlist'],
  },
  'new email to a waitlist': { words: ['Write to everyone', 'It goes on, also after a restart.', 'Sent before', 'News', '0 of 1 sent'], controls: ['Back', 'Subject', 'Text', 'Postal address', 'Send to 1 person', 'Open'] },
  'email to a waitlist': { words: ['News', 'Sent 0 of 1', 'Waiting 1', 'Failed 0', 'What you wrote', 'We open soon.', 'You can leave this page.'], controls: ['Back'] },
  'Twenty, not connected': {
    words: ['Connect Twenty', 'Each person who writes becomes a contact, and is updated the next time.', 'Change it if you run Twenty yourself.'], // T36, connect.twenty.off
    controls: ['Address of your Twenty', 'API key', 'Connect'],
  },
  users: { words: ['Everyone who can sign in here.', 'admin', 'you', 'person-'], controls: ['Add user', 'Remove person-', 'Change password'], headings: ['User', 'Added'] },
  tokens: { words: ['Script', 'read', 'All', 'Never', 'No end', 'Connected apps'], controls: ['New token', 'Revoke Script'], headings: ['Name', 'May', 'Forms', 'Last used', 'Until'] },
  consent: {
    words: [(d) => `Let ${d.consent.client} in?`, 'It acts as admin', 'you go back to 127.0.0.1:9', 'http://127.0.0.1:9/callback', 'You can disconnect it at any time in API tokens.'],
    controls: ['Read', 'Write', 'Delete', 'All forms', 'Only the ones I choose', 'Quiet', 'Contact', 'Allow', "Don't allow"],
  },
};
