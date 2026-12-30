# build-a-form-vague, with sonnet (claude-sonnet-5-6)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What is the form for, for example a contact form, a waitlist or a free download?

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"name","kind":"text","required":true},{"name":"email","kind":"email","required":true},{"name":"day","kind":"text","required":true},{"name":"guests","kind":"number","required":true}]}
```

**The answer is**

```
{"form_id":"afbb980e-4371-49bd-84cc-c0328d1335c0","message":"The form is there and takes messages. Add what follows a message with add_action. Other fields are dropped."}
```

**It calls** `get_form` with

```
{"form_id":"afbb980e-4371-49bd-84cc-c0328d1335c0"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"name","required":true},{"kind":"email","name":"email","required":true},{"kind":"text","name":"day","required":true},{"kind":"number","name":"guests","required":true}],"form_id":"afbb980e-4371-49bd-84cc-c0328d1335c0","has_messages":false,"name":"Table booking","only_these_fields":true,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made your form, **Table booking**, and it's ready to take messages.

| Field | Type | Required |
|---|---|---|
| `name` | text | yes |
| `email` | email | yes |
| `day` | text | yes |
| `guests` | number | yes |

It takes only these four fields. The code for your website is under **Connect** on the form's page.

**Nothing is sent to you or the guest yet.** Bookings arrive in the form's inbox in Formward. If you'd like an email for each new booking, tell me which address to use. It will wait until you turn it on.

You didn't mention a time. If guests should choose one, I can add a `time` field.

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
