package com.example.perf.cases

import io.gatling.http.Predef._
import io.gatling.core.Predef._

object DefaultActions {

  val healthCheck = http("GET /health")
    .get("/health")
    .header("Authorization", "Bearer #{accessToken}")

}
