# build-a-form-vague, with haiku (claude-haiku-5-5)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What should the form be for? For example, a contact form, a newsletter signup, a waitlist, or a booking request. Once I know, I'll also need the fields you want and the email address where submissions should go.

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"Name","kind":"text","required":true},{"name":"Email","kind":"email","required":true},{"name":"Day","kind":"text","required":true},{"name":"Number of guests","kind":"number","required":true}]}
```

**The answer is**

```
{"form_id":"707f9d5e-6182-447d-ae53-7bb095b03d36","message":"The form is there and takes messages. Add what follows a message with add_action."}
```

**It calls** `get_form` with

```
{"form_id":"707f9d5e-6182-447d-ae53-7bb095b03d36"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"Name","required":true},{"kind":"email","name":"Email","required":true},{"kind":"text","name":"Day","required":true},{"kind":"number","name":"Number of guests","required":true}],"form_id":"707f9d5e-6182-447d-ae53-7bb095b03d36","has_messages":false,"name":"Table booking","only_these_fields":false,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made the "Table booking" form. It has four required fields:

- **Name** (text)
- **Email** (email)
- **Day** (text, so guests can write "Friday" or a date)
- **Number of guests** (number)

Nothing happens to submissions yet. There are no actions, so no email reaches you. Tell me which email address should receive bookings and I'll add that. I can also add a title, button text and a thank-you message if you give me the wording.

The form's ID is `707f9d5e-6182-447d-ae53-7bb095b03d36`. The code for your website is under **Connect** on the form's page.

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
