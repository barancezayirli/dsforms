# build-a-form-vague, with sonnet (claude-sonnet-5-6)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What is the form for? For example, a contact form, a waitlist, a feedback form or a signup that gives visitors a free download.

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"name","kind":"text","required":true},{"name":"email","kind":"email","required":true},{"name":"day","kind":"text","required":true},{"name":"guests","kind":"number","required":true}]}
```

**The answer is**

```
{"form_id":"9b709608-e145-418d-aa5e-278885e6dc75","message":"The form is there and takes messages. Add what follows a message with add_action. Other fields are dropped."}
```

**It calls** `get_form` with

```
{"form_id":"9b709608-e145-418d-aa5e-278885e6dc75"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"name","required":true},{"kind":"email","name":"email","required":true},{"kind":"text","name":"day","required":true},{"kind":"number","name":"guests","required":true}],"form_id":"9b709608-e145-418d-aa5e-278885e6dc75","has_messages":false,"name":"Table booking","only_these_fields":true,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made your **Table booking** form, and it takes messages now. All four fields are required:

| Field | Type |
|---|---|
| `name` | text |
| `email` | email |
| `day` | text, so guests can type it as they like |
| `guests` | number |

Any other field sent to the form is dropped.

The code for your website is under **Connect** on the form's page.

**You won't be emailed about new bookings yet.** They only arrive in the form's inbox in Formward. If you'd like an email for each one, tell me which address to use. You'll then get a page where you turn it on.

The form also doesn't ask for a time. If you need one, I can add it.

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
