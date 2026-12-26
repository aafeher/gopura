---
name: endpoint
description: Add or change an operation of the Gopura API, including its permission, errors, OpenAPI description and generated client.
argument-hint: "[operation, for example cancel a request]"
---

# Add or change an API operation

Read the API conventions in `docs/development.md` and "Authorization" in `docs/security.md` first.

1. **Rule first.** Put the decision into `internal/access`, with tests, forbidden cases first. The handler only translates between HTTP and the domain.
2. **Shape:** path, method, input with limits, output. `GET` changes nothing. Return only the fields the caller may see.
3. **Permission:** declare it on the route, and check it again in the domain for the specific object. An object the caller may not see answers 404.
4. **Errors:** a stable `code` for each case the interface has to explain. Add the text to `errors.json` in English and Hungarian.
5. **Change of access?** Assignment, work item, log entry and job in one transaction. No call to Keycloak in the request.
6. **Repeats and conflicts:** what happens on a second click, and when two people decide at once?
7. **Tests:** allowed, refused by role, refused for a foreign object, invalid input, conflict. Check that no secret and no foreign data is in the answer.
8. **Generate** the OpenAPI file and the client, and read the difference. An incompatible change needs a decision once 1.0 is out.
