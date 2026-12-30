// Puts the page (every file in web/) into the website's S3 bucket, together with config.js, which tells
// the page where the API is. Run it with: ./bin/npm run upload (after npm run deploy).
import { readdir, readFile } from "node:fs/promises";
import { ApiGatewayV2Client, GetApisCommand } from "@aws-sdk/client-apigatewayv2";
import { PutObjectCommand, S3Client } from "@aws-sdk/client-s3";

const STAGE = "local";
const BUCKET = `ev-chargers-web-${STAGE}`;
// Serverless names the HTTP API "<stage>-<service>".
const API_NAME = `${STAGE}-ev-chargers`;
const CONTENT_TYPES = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".ico": "image/x-icon",
};

// The API gets a new ID every time MiniStack starts, so we look it up instead of writing it anywhere.
const findApiUrl = async () => {
  const { Items: apis = [] } = await new ApiGatewayV2Client({}).send(new GetApisCommand({}));
  const api = apis.find((a) => a.Name === API_NAME);
  if (!api) throw new Error(`There is no API "${API_NAME}". Run ./bin/npm run deploy first.`);
  // The address that works from the browser with MiniStack (the same as npm run url prints).
  return `http://${api.ApiId}.execute-api.localhost:4566`;
};

// MiniStack only understands the bucket name in the path, not in the host name.
const s3 = new S3Client({ forcePathStyle: Boolean(process.env.AWS_ENDPOINT_URL) });

const put = (key, body, contentType) =>
  s3.send(
    new PutObjectCommand({
      Bucket: BUCKET,
      Key: key,
      Body: body,
      // Without the right type the browser downloads index.html instead of showing it.
      ContentType: contentType,
      // The browser asks again every time: after a restart of MiniStack config.js has a new API address.
      CacheControl: "no-cache",
    }),
  );

const apiUrl = await findApiUrl();

for (const file of await readdir("web")) {
  if (file === "config.js") continue; // written below, never taken from the folder
  const extension = file.slice(file.lastIndexOf("."));
  await put(file, await readFile(`web/${file}`), CONTENT_TYPES[extension] ?? "application/octet-stream");
  console.log("Uploaded", file);
}

await put("config.js", `window.EV_CONFIG = ${JSON.stringify({ apiUrl })};\n`, CONTENT_TYPES[".js"]);
console.log("Uploaded config.js (API:", apiUrl + ")");

console.log(`
The page:  http://${BUCKET}.s3-website.localhost:4566/index.html
           (Chrome or Firefox. Always with /index.html: MiniStack lists the files for /.)`);
