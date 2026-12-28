package com.example.perf.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.{ChainBuilder, ScenarioBuilder}
import com.example.perf.cases._
import com.example.perf.feeders._

object PetsScenario {
  def apply(): ScenarioBuilder = new PetsScenario().scn
}

class PetsScenario {

  val chain: ChainBuilder = feed(PetsFeeder.pets)
    .exec(PetsActions.listPets)
    .exec(PetsActions.createPet)
    .exec(PetsActions.deletePet)

  val scn: ScenarioBuilder = scenario("Pets Scenario")
    .exec(chain)

}
