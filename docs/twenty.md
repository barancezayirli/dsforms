# Twenty

[Twenty](https://twenty.com) is a CRM, an address book for your contacts.
Formward can save each person who writes to a form as a contact there. It works
with Twenty's own cloud and with a Twenty that you run yourself, version 1.17 or
newer.

## What you need: an API key

In Twenty, make a role for Formward with exactly these rights:

- **See** and **Edit** on **People**
- **See** and **Edit** on **Companies**
- **See** and **Edit** on **Notes**
- **See** and **Edit** on **Note Targets**. You find it under
  **Advanced objects** in the role.

Formward needs no other right. On an older Twenty, **Note Targets** takes no
rights, and the first three are enough.

Then go to **Settings**, then **Developers** (older versions call it
**APIs & Webhooks**). Make an API key with that role. Twenty asks until when the
key is good, and shows the key once. Copy it.

## Connect

Open a form, click **After a submit**, then **Add an action**, then
**Save in Twenty**.

- **Address of your Twenty**: leave it as it is for Twenty's cloud. Change it if
  you run Twenty yourself.
- **API key**: paste it.

Click **Connect**. One connection serves all your forms.

## What goes where

You then see two columns, **In your form** and **In Twenty**. Formward has filled
in the fields it knows. For each field of your form choose **Name**, **Email**,
**Company**, **Note**, **Do not save**, or a text or phone field of Twenty, your
own fields included.

At least one field has to go to **Name** or **Email**. Only **Name** and
**Note** can take two fields. Click **Save**. A form saves people in Twenty
once.

## What it does with a message

- It looks for a person with the same email address. If there is none, it makes
  one.
- It fills only fields that are empty. What you or a colleague typed in Twenty
  is not written over.
- A company is linked if the person has none. If there is no company of that
  name, it is made.
- What you chose as **Note** is added to the person as a note, named after the
  form.
- What Twenty can't take, such as a phone number without a leading "+", is put
  in the note.
- A message with neither a name nor an email address is not saved.

Each message's page shows how it went, under **What happened next**. See
[After a submit](after-a-submit.md) for the tries and **Try again**.

**Send a test** on a saved action checks that Twenty answers, that the key works
and that the chosen fields are there. It saves nobody.

## When the key stops working

This happens when the key has ended, or was taken away in Twenty. New people are
then not saved. Nothing is lost: the messages are in your inbox. Open the Twenty
page, with **Change** on the action, paste a new key and click **Connect again**.
Then click **Try … messages again**, which shows how many there are.

If the key may not see something, the page says which right is missing. Give the
role that right in Twenty, or use another key.

## Disconnect

Open the Twenty page with **Change** and click **Disconnect**. Formward deletes
its copy of the key. Your forms keep their action, which saves nobody until you
connect again.

Also take the key away in Twenty. A [backup](operations.md#backups) made while
you were connected still holds the key.
