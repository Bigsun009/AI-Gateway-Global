# Parallel Russian and English editions

The Russian private project is the development baseline. The English public edition must use a separate Git repository and independent public history, not a public fork carrying the private repository's history. Both editions retain the same milestone version, stable API contracts, schemas, toolchain and functional tests.

For each milestone: (1) implement and test functionality in the private baseline; (2) apply the reviewed English localization overlay, including new strings, documentation and diagnostic messages; (3) run translation coverage and format-string checks; (4) preserve multilingual classifier inputs and Unicode tests; (5) review source provenance, licenses and private-data exclusions; (6) run the full tests and Windows build for the English edition; (7) publish one reviewed public commit without automatic releases or CI usage. Public contributions should be reviewed and selectively integrated into the shared functional baseline, not blindly merged into the private tree.

Never publish a private `.git` directory, old history, real model/runtime files, user settings, keys or project data. Use a fresh tracked-file manifest and check source and documentation before every public update.

## Localization preview scope

454 unique direct HMI literals translated in 11 production files. A single expected theme label in a test was updated; theme colors and IDs are unchanged. Dynamic messages from Core, model inspection, DevKit, service and command-line code and historical documentation remain to be localized. Russian language recognition terms and Unicode tests are intentional and must not be removed. The five approved support documents and the agent connection guide have English counterparts. The project record retains the 15 sections and milestone history.

The owner authorized publication of the Global edition and confirmed ownership of the imported original components. Keep the public preview status explicit until remaining localization and native verification are complete.
