terraform {
  required_providers {
    greeting = {
      source  = "polybridge.local/polybridge/greeting"
      version = "0.1.0"
    }
  }
}

data "greeting_hello" "example" {
  name = "PolyBridge"
}

output "message" {
  value = data.greeting_hello.example.message
}
