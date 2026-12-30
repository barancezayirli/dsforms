# build-a-form-vague, with sonnet (claude-sonnet-5-6)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What is the form for? For example, a contact form, a waitlist signup, a feedback form, or a freebie download.

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"name","kind":"text","required":true},{"name":"email","kind":"email","required":true},{"name":"day","kind":"text","required":true},{"name":"people","kind":"number","required":true}]}
```

**The answer is**

```
{"form_id":"699b09c6-978f-4803-a570-b12d53b162ea","message":"The form is there and takes messages. Add what follows a message with add_action. Other fields are dropped."}
```

**It calls** `get_form` with

```
{"form_id":"699b09c6-978f-4803-a570-b12d53b162ea"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"name","required":true},{"kind":"email","name":"email","required":true},{"kind":"text","name":"day","required":true},{"kind":"number","name":"people","required":true}],"form_id":"699b09c6-978f-4803-a570-b12d53b162ea","has_messages":false,"name":"Table booking","only_these_fields":true,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made the **Table booking** form, and it takes messages now.

| Field | Type | Required |
|---|---|---|
| `name` | text | yes |
| `email` | email | yes |
| `day` | text | yes |
| `people` | number | yes |

Any other fields sent to it are dropped.

**To put it on your website,** copy the code under **Connect** on the form's page. The form ID is `699b09c6-978f-4803-a570-b12d53b162ea`.

**Nothing is sent to you or your guests yet.** Bookings only arrive in the form's inbox. Sending the form doesn't confirm a table, so reply to each guest to confirm.

Would you like an email for each new booking? If so, which address should it go to? It will do nothing until you turn it on.

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
