import { fileURLToPath } from "node:url";
import { buildSchemaPackage } from "../../scripts/build-schema-package.mjs";

buildSchemaPackage(fileURLToPath(new URL("../", import.meta.url)), "character-card-workshop");
