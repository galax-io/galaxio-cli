package com.example.perf.cases

import io.gatling.http.Predef._
import io.gatling.core.Predef._

object OrdersActions {

  // TODO prerequest script: pm.variables.set("traceId", "trace-456");
  // TODO prerequest script: console.log("prepare request");
  val createOrder = http("POST /api/v1/orders")
    .post("/api/v1/orders")
    .header("Content-Type", "application/json")
    .header("X-Trace-Id", "#{traceId}")
    .header("X-API-Key", "#{apiKey}")
    .body(ElFileBody("bodies/createOrder.json"))
    .asJson

  // TODO prerequest script: pm.variables.set("traceId", "trace-456");
  // TODO prerequest script: console.log("prepare request");
  val getOrder = http("GET /api/v1/orders/{orderId}")
    .get("/api/v1/orders/#{orderId}")
    .queryParam("expand", "#{expand}")
    .header("X-API-Key", "#{apiKey}")

}
