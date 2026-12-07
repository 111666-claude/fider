import { http, Result, querystring } from "@fider/services"
import { RoadmapStageCapacity, RoadmapWaitlistResponse } from "@fider/models"

// getRoadmapCapacities returns every configured roadmap stage capacity with
// its occupied and waiting counts.
export const getRoadmapCapacities = async (): Promise<Result<RoadmapStageCapacity[]>> => {
  return await http.get<RoadmapStageCapacity[]>("/api/v1/roadmap/capacities")
}

// getRoadmapWaitlist returns the active stable-FIFO waitlist of one stage.
export const getRoadmapWaitlist = async (status: string): Promise<Result<RoadmapWaitlistResponse>> => {
  return await http.get<RoadmapWaitlistResponse>(`/api/v1/roadmap/waitlist${querystring.stringify({ status })}`)
}

// setRoadmapCapacity creates or updates the optional capacity of a stage.
// Pass null to remove the cap (the stage returns to unlimited behavior).
export const setRoadmapCapacity = async (status: string, capacity: number | null): Promise<Result<RoadmapStageCapacity>> => {
  return await http.put<RoadmapStageCapacity>(`/api/v1/roadmap/stages/${status}/capacity`, { capacity })
}

// removeRoadmapCapacity deletes the cap and drains the stage waitlist.
export const removeRoadmapCapacity = async (status: string): Promise<Result> => {
  return await http.delete(`/api/v1/roadmap/stages/${status}/capacity`)
}
