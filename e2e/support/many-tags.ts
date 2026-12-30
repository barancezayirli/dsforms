import { beside } from './happened.ts';

/** Puts so many tags on 25 new messages of a form, "tag 0" and on, ten a message: more than an inbox shows from 201 on. */
export function manyTags(file: string, form: string, many = 250): void {
  beside(file, (db) => {
    db.prepare("INSERT INTO submissions (id, form_id, data) WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 25) SELECT 'tagged-' || n, ?, '{\"name\":\"Ada\"}' FROM i").run(form);
    db.prepare("INSERT INTO tags (submission_id, form_id, key, name) WITH RECURSIVE i(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM i WHERE n < ?) SELECT 'tagged-' || (1 + n / 10), ?, 'tag ' || n, 'tag ' || n FROM i").run(many - 1, form);
  });
}
