package com.example.perf.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.ScenarioBuilder
import com.example.perf.cases._

object PetsScenario {
  def apply(): ScenarioBuilder = new PetsScenario().scn
}

class PetsScenario {

  val scn: ScenarioBuilder = scenario("Pets Scenario")
    .exec(PetsActions.listPets)
    .exec(PetsActions.createPet)
    .exec(PetsActions.deletePet)

}
