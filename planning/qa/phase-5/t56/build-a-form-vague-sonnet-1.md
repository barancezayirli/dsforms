# build-a-form-vague, with sonnet (claude-sonnet-5-6)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What is the form for? For example, a contact form, a waitlist or newsletter signup, a feedback form, or a free download in exchange for an email.

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"name","kind":"text","required":true},{"name":"email","kind":"email","required":true},{"name":"day","kind":"text","required":true},{"name":"guests","kind":"number","required":true}]}
```

**The answer is**

```
{"form_id":"5d01bdf6-1c49-4cc6-b5ff-a948392a7f1b","message":"The form is there and takes messages. Add what follows a message with add_action."}
```

**It calls** `get_form` with

```
{"form_id":"5d01bdf6-1c49-4cc6-b5ff-a948392a7f1b"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"name","required":true},{"kind":"email","name":"email","required":true},{"kind":"text","name":"day","required":true},{"kind":"number","name":"guests","required":true}],"form_id":"5d01bdf6-1c49-4cc6-b5ff-a948392a7f1b","has_messages":false,"name":"Table booking","only_these_fields":false,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made the form **Table booking**, and it takes messages now.

| Field | Type | Required |
|---|---|---|
| `name` | text | yes |
| `email` | email | yes |
| `day` | text | yes |
| `guests` | number | yes |

The code for your website is under **Connect** on the form's page.

**You won't be emailed about new bookings yet.** They arrive in your Formward inbox. If you'd like an email for each one, tell me which address to send it to. A person then has to turn it on before it sends anything.

The form doesn't ask for a time. If guests should choose one, I can add a `time` field.

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
