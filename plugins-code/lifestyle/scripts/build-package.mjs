import { fileURLToPath } from "node:url";
import { buildSchemaPackage } from "../../scripts/build-schema-package.mjs";

buildSchemaPackage(process.env.AMITIA_LIFESTYLE_SOURCE || fileURLToPath(new URL("../", import.meta.url)), "lifestyle");
