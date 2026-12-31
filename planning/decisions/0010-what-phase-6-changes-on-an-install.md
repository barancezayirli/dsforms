# 10. What phase 6 changes on an install

Status: Accepted (lead, 2026-12-31, at the end of phase 6; told to the owner)

## Decision
An install has nothing of the hosted service. Beside its two new settings (usage data, which is off, and a postal address for emails to a waitlist, which may stay empty) these things are different after the update, each because one program serves both and the new way is better for both:
- An email to a waitlist that the mail server puts off is tried again after 1, 10 and then every 30 minutes, and the page of the email says so. Four tries in all where the setting says nothing, no longer three.
- Whoever is removed from a waitlist also goes from the record of the emails that were sent to it. The numbers stay.
- The email that confirms a sign-up has the postal address, where one is given.
- A `BASE_URL` with a "/" at its end works as it does without.
- A closed form that is embedded in a page no longer offers "Try again".

## Why
- The first two were found as the privacy text was read beside the program: what it says of removing somebody has to be true, and three tries within two minutes lose people whose mail server asks for some patience. An install's owner has the same duties toward the people on a list.
- A rule of its own for installs would be a second way through the same code, with tests of its own, to keep a worse behaviour.

## What follows
- `docs/upgrading.md` names what an owner notices.
- R16 and AC15 of `planning/specs/ready-to-launch.md` point here.
