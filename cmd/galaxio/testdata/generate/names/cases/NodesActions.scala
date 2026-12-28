package com.example.perf.cases

import io.gatling.http.Predef._
import io.gatling.core.Predef._

object NodesActions {

  val createNode = http("POST /nodes")
    .post("/v1/nodes")
    .body(ElFileBody("bodies/createNode.json"))
    .asJson
    .check(status is 200)

  val traceNodes = http("TRACE /nodes")
    .httpRequest("TRACE", "/v1/nodes")
    .check(status is 200)

  val createQuote = http("POST /quotes")
    .post("/v1/quotes")
    .body(ElFileBody("bodies/createQuote.json"))
    .asJson
    .check(status is 200)

  val getTheDetailsOfAVeryLongResourceNameThatDoesNotFitIntoOneLineOfTheGeneratedProjectAndHasToBeWrappedByTheGenerator = http(
    "GET /a/very/long/path/that/does/not/fit/into/one/line/of/the/generated/project/and/has/to/be/wrapped/by/the/generator/{identifier}/details",
  )
    .get(
      "/v1/a/very/long/path/that/does/not/fit/into/one/line/of/the/generated/project/and/has/to/be/wrapped/by/the/generator/#{identifier}/details",
    )
    .header(
      "Cookie",
      "a-very-long-cookie-name-for-the-first-value=#{aVeryLongCookieNameForTheFirstValue}; a-very-long-cookie-name-for-the-second-value=#{aVeryLongCookieNameForTheSecondValue}",
    )
    .check(status is 200)

}
