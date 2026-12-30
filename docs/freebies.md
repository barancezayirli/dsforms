# Freebies

A freebie is something you give back to whoever fills in a form: a guide, a
catalogue or a discount page.

## Set one up

Open a form, click **Freebie**, then **Add a freebie**.

- **A file**: up to 10 MB for a form. A program or a script can't be given.
- **A link**: the address of a page or a file elsewhere. **Name on the page** is
  optional.

Then write the email: a **Subject** and a **Text**. You can use `{{name}}` and
`{{email}}` in them. Click **Save changes**. **See the page** and
**See the email** show you what the visitor gets.

## What the visitor gets

The visitor gets it on the thank-you page and by email. If the form sends
visitors to a page of your own (see [After a submit](after-a-submit.md)), they
get it only by email.

A program that posts to the form and asks for JSON gets the address of the
thank-you page, as `thanks`, next to `"success": true`.

The email needs a mail server ([Configuration](configuration.md)) and an email
address in the message. Without them the visitor can still get it on the page.

The address is the field named `email`. A form that takes only the fields you
chose and has none of that name uses the first field of the kind Email.

A held message gets nothing until you click **Not spam**.

## The link

A link to get the freebie works for 30 days. After that the page says
"This link has run out" and asks to fill in the form again. If you click
**Remove** on the freebie, people who have it can no longer get it.

## How many emails

- One email with the freebie for each address and form.
- At most 3 emails a day go to an address that a visitor typed. This counts the
  freebie emails and the waitlist confirmations together.

## Who got it

**Who got it** lists each person, when, and how they got it. If an email did not
go out, the line says why. **Send again** sends it once more, with a new link. The
old link keeps working.
