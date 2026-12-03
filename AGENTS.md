# Lua experiment

This experiment develops a Lua implementation in Go. These rules apply to our own code, tools, and documentation.
Downloaded reference checkouts under `refrences/` retain their upstream layout and conventions.

## Language and tooling

- Use Go for the implementation and for project tooling whenever practical.
- Prefer the Go standard library and existing project tools before adding dependencies or another language.
- If a non-Go tool is necessary, keep its role small and explain the reason.

## Formatting and file size

- Format all Go code with `gofmt`.
- Keep lines within 120 columns, including comments.
  Split expressions, declarations, and comments at natural boundaries.
- Preserve `gofmt` output when wrapping lines; do not introduce formatting that `gofmt` would undo.
- Target no more than 500 lines per file. Split larger files by responsibility within the existing package.
- Do not shorten names or create unnecessary packages merely to satisfy a line or file-size target.

## Comments

- Write comments in lower case, including the first word. Identifiers keep their exact spelling.
- Do not narrate code. A comment that restates what the next lines do should be deleted.
- Add a comment only when the code cannot explain itself: an unusual choice made for performance,
  an invariant another part of the code relies on, or a constraint imposed from outside.

## Packages and files

- Group related behavior into cohesive packages with clear responsibilities.
- Keep packages reasonably sized. Avoid tiny packages that add navigation or API overhead without a useful boundary.
- Split code into another package when it establishes a meaningful responsibility, not just to reduce file size.
- Name files for the behavior or concepts they contain.
- Avoid repeating the package name as the filename: use `parser/statements.go`, not `parser/parser.go`.
- Keep closely related implementation files and tests in their logical package.

## Naming

- Do not abbreviate names of functions, methods, variables, parameters, fields, types, packages, or files.
- The only exceptions are established Go idioms, such as `ctx` for `context.Context` and `err` for an error.
- Write words in full: use `function`, `value`, `statement`, and `expression`, not `fn`, `val`, `stmt`, or `expr`.
- An abbreviation being understandable or common in another codebase does not make it an allowed Go idiom.
- Choose descriptive full names; descriptive intent alone does not excuse an abbreviation.
- Use clear receiver names rather than treating single-letter receivers as a requirement.
- Follow Go identifier casing and initialism conventions, such as `URL` and `ID`.
- Avoid redundant package prefixes in exported names when the package already supplies the context.

## Tracking what is missing

- `TODO.md` lists what the runtime does not yet provide. Remove an item in the change that implements it, and
  add one when a change knowingly leaves something out.

## Reference material

- Keep downloaded third-party implementations and reference material under `refrences/`.
- Keep that directory excluded from version control. Do not add reference checkouts as submodules or vendor them.
- Provide Markdown versions of reference documents, preserving headings, links, and code examples.
- Verify each conversion, then remove the original non-Markdown document from the reference working directories.
- Do not convert or remove source code, test fixtures, or build configuration merely because they contain text.
- Preserve original source files within upstream checkouts so they remain useful for comparison.
- Record reference versions, commit identifiers, source URLs, and conversion notes in the reference index.
