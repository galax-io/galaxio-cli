package com.example.perf.cases

import io.gatling.http.Predef._
import io.gatling.core.Predef._

object HttpbinOrgActions {

  val getGet = http("GET /get")
    .get("/get")
    .check(status is 200)

}
