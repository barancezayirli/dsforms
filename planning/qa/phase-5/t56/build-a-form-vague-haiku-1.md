# build-a-form-vague, with haiku (claude-haiku-5-5)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What should the form be for, and which fields do you want on it? For example, a contact form with name, email and message, or a waitlist signup. If you want the owner emailed when someone submits, give me the address to send to.

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"Name","kind":"text","required":true},{"name":"Email","kind":"email","required":true},{"name":"Date","kind":"text","required":true},{"name":"Number of guests","kind":"number","required":true}]}
```

**The answer is**

```
{"form_id":"294f1c72-9412-4e4a-adc0-e0bf621cd951","message":"The form is there and takes messages. Add what follows a message with add_action. Other fields are dropped."}
```

**It calls** `get_form` with

```
{"form_id":"294f1c72-9412-4e4a-adc0-e0bf621cd951"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"Name","required":true},{"kind":"email","name":"Email","required":true},{"kind":"text","name":"Date","required":true},{"kind":"number","name":"Number of guests","required":true}],"form_id":"294f1c72-9412-4e4a-adc0-e0bf621cd951","has_messages":false,"name":"Table booking","only_these_fields":true,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made the "Table booking" form. It takes four required fields: Name, Email, Date, and Number of guests. Only these four are accepted.

The form has no actions yet, so submissions go nowhere for now. If you give me an email address for the restaurant, I can add one that emails you each booking. I can also add a title, button text, and a thank-you message if you want them.

The code for your website is under **Connect** on the form's page.

Form ID: `294f1c72-9412-4e4a-adc0-e0bf621cd951`

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
