data "archive_file" "lambda_zip" {
  type        = "zip"
  source_file = "${path.module}/../../lambda/bootstrap"
  output_path = "${path.module}/../../lambda/function.zip"
}

data "aws_caller_identity" "current" {}

locals {
  contact_lambda_name = "${var.project_name}-contact-backend"
  contact_log_group   = "/aws/lambda/${local.contact_lambda_name}"
}

resource "aws_iam_role" "lambda_exec_role" {
  name = "${var.project_name}-contact-lambda-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Action = "sts:AssumeRole"
      Effect = "Allow"
      Principal = {
        Service = "lambda.amazonaws.com"
      }
    }]
  })
}

resource "aws_iam_policy" "lambda_policy" {
  name        = "${var.project_name}-contact-lambda-policy"
  description = "Allows Lambda to publish contact submissions to SNS, write CloudWatch logs, and update contact rate limits"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = "sns:Publish"
        Resource = aws_sns_topic.contact_notifications.arn
      },
      {
        Effect = "Allow"
        Action = [
          "logs:CreateLogStream",
          "logs:PutLogEvents"
        ]
        Resource = "arn:aws:logs:${var.aws_region}:${data.aws_caller_identity.current.account_id}:log-group:${local.contact_log_group}:log-stream:*"
      },
      {
        Effect   = "Allow"
        Action   = ["dynamodb:UpdateItem"]
        Resource = aws_dynamodb_table.contact_rate_limit.arn
      }
    ]
  })
}

resource "aws_iam_role_policy_attachment" "lambda_policy_attach" {
  role       = aws_iam_role.lambda_exec_role.name
  policy_arn = aws_iam_policy.lambda_policy.arn
}

resource "aws_cloudwatch_log_group" "contact_lambda" {
  name = local.contact_log_group
}

resource "aws_sns_topic" "contact_notifications" {
  name = "${var.project_name}-contact-notifications"
}

resource "aws_dynamodb_table" "contact_rate_limit" {
  name         = "${var.project_name}-contact-rate-limit"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "rate_limit_key"

  attribute {
    name = "rate_limit_key"
    type = "S"
  }

  ttl {
    attribute_name = "expires_at"
    enabled        = true
  }
}

resource "aws_lambda_function" "contact_lambda" {
  filename         = data.archive_file.lambda_zip.output_path
  function_name    = local.contact_lambda_name
  role             = aws_iam_role.lambda_exec_role.arn
  handler          = "bootstrap"
  runtime          = "provided.al2023"
  architectures    = ["arm64"]
  source_code_hash = data.archive_file.lambda_zip.output_base64sha256
  timeout          = 10

  environment {
    variables = {
      SNS_TOPIC_ARN    = aws_sns_topic.contact_notifications.arn
      RATE_LIMIT_TABLE = aws_dynamodb_table.contact_rate_limit.name
    }
  }
}

resource "aws_lambda_function_url" "contact_url" {
  function_name      = aws_lambda_function.contact_lambda.function_name
  authorization_type = "NONE"

  cors {
    allow_credentials = false
    allow_origins     = ["*"]
    allow_methods     = ["POST"]
    allow_headers     = ["content-type"]
    max_age           = 86400
  }
}

output "contact_lambda_url" {
  description = "URL pública para invocar la Lambda desde el Frontend"
  value       = aws_lambda_function_url.contact_url.function_url
}

output "contact_notifications_topic_arn" {
  description = "SNS topic ARN; configure notification subscriptions outside this repository"
  value       = aws_sns_topic.contact_notifications.arn
}
