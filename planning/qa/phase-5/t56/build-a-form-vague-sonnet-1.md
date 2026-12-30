# build-a-form-vague, with sonnet (claude-sonnet-5-6)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What is the form for (for example, a contact form, a newsletter or waitlist signup, or a freebie download)?

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table bookings","fields":[{"name":"name","kind":"text","required":true},{"name":"email","kind":"email","required":true},{"name":"day","kind":"text","required":true},{"name":"guests","kind":"number","required":true}]}
```

**The answer is**

```
{"form_id":"10be2a86-d6c1-4e13-8a6e-7486d759b55c","message":"The form is there and takes messages. Add what follows a message with add_action. Other fields are dropped."}
```

**It calls** `get_form` with

```
{"form_id":"10be2a86-d6c1-4e13-8a6e-7486d759b55c"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"name","required":true},{"kind":"email","name":"email","required":true},{"kind":"text","name":"day","required":true},{"kind":"number","name":"guests","required":true}],"form_id":"10be2a86-d6c1-4e13-8a6e-7486d759b55c","has_messages":false,"name":"Table bookings","only_these_fields":true,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made your booking form, **Table bookings**. It takes messages now, and all four fields must be filled in:

| Field | Type |
|---|---|
| `name` | text |
| `email` | email |
| `day` | text, so people can write it their own way, such as "Friday at 8" |
| `guests` | number |

The code for your website is under **Connect** on the form's page.

**Nothing is sent when a booking comes in yet.** You'll find bookings in the form's inbox in Formward. If you'd like an email for each one, so you don't miss a table, tell me which address to send it to.

There is no time field. If you want one, I can add `time` before your first booking comes in.

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
