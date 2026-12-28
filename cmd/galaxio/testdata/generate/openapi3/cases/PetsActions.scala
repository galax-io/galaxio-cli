package com.example.perf.cases

import io.gatling.http.Predef._
import io.gatling.core.Predef._

object PetsActions {

  val listPets = http("GET /pets")
    .get("/api/v3/pets")
    .queryParam("limit", "#{limit}")
    .check(status is 200)

  val createPet = http("POST /pets")
    .post("/api/v3/pets")
    .body(ElFileBody("bodies/createPet.json"))
    .asJson
    .check(status is 201)

  val deletePet = http("DELETE /pets/{petId}")
    .delete("/api/v3/pets/#{petId}")
    .header("X-Trace-Id", "#{xTraceId}")
    .check(status is 204)

}
