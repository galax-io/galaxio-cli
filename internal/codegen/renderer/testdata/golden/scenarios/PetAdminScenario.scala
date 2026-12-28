package org.galaxio.performance.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.{ChainBuilder, ScenarioBuilder}
import org.galaxio.performance.cases._
import org.galaxio.performance.feeders._

object PetAdminScenario {
  def apply(): ScenarioBuilder = new PetAdminScenario().scn
}

class PetAdminScenario {

  val chain: ChainBuilder = feed(PetAdminFeeder.petAdmin)
    .exec(PetAdminActions.createPet)

  val scn: ScenarioBuilder = scenario("PetAdmin Scenario")
    .exec(chain)

}
