const assert = require("node:assert/strict");
const test = require("node:test");
const { handler } = require("./index");

test("adds security headers and preserves existing response headers", async () => {
  const response = {
    status: "200",
    headers: {
      "content-type": [{ key: "Content-Type", value: "text/html" }],
    },
  };
  const result = await handler({
    Records: [{ cf: { response } }],
  });

  assert.equal(result, response);
  assert.equal(result.headers["content-type"][0].value, "text/html");
  assert.equal(result.headers["strict-transport-security"][0].value, "max-age=31536000");
  assert.match(result.headers["content-security-policy"][0].value, /object-src 'none'/);
  assert.equal(result.headers["x-content-type-options"][0].value, "nosniff");
  assert.equal(result.headers["x-frame-options"][0].value, "DENY");
});

test("fails explicitly when the CloudFront response is missing", async () => {
  await assert.rejects(handler({}), /CloudFront response is missing/);
});
